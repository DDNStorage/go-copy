/*
 * Copyright 2025 Data Direct Networks
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// CopyManagerConfig holds configuration for the copy manager
type CopyManagerConfig struct {
	SourceConfig *RcloneConfig
	TargetConfig *RcloneConfig
	SourceBucket string
	TargetBucket string
	SourcePath   string
	TargetPath   string
	WorkerCount  int
	Verbose      bool
	Verify       bool
	HTTPTrace    string
}

// CopyManager orchestrates the entire copy operation
type CopyManager struct {
	config          CopyManagerConfig
	s3Manager       *S3ClientManager
	progressTracker *ProgressTracker
}

// NewCopyManager creates a new copy manager
func NewCopyManager(config CopyManagerConfig) *CopyManager {
	return &CopyManager{
		config: config,
	}
}

// Run executes the copy operation
func (cm *CopyManager) Run(filesFromPath string) error {
	ctx := context.Background()

	// Initialize S3 clients
	var err error
	cm.s3Manager, err = NewS3ClientManager(cm.config.SourceConfig, cm.config.TargetConfig, cm.config.HTTPTrace)
	if err != nil {
		return fmt.Errorf("failed to create S3 clients: %w", err)
	}

	if cm.config.Verbose {
		fmt.Printf("Initialized S3 clients\n")
	}

	// Load file list
	files, err := LoadFileList(filesFromPath, cm.config.SourcePath, cm.config.TargetPath)
	if err != nil {
		return fmt.Errorf("failed to load file list: %w", err)
	}

	if cm.config.Verbose {
		fmt.Printf("Loaded %d files from %s\n", len(files), filesFromPath)
	}

	// Calculate total bytes for progress tracking
	totalBytes, err := cm.calculateTotalBytes(ctx, files)
	if err != nil {
		if cm.config.Verbose {
			fmt.Printf("Warning: Could not calculate total size, progress will show file count only: %v\n", err)
		}
		totalBytes = 0 // Fallback to 0 if we can't calculate
	}

	if cm.config.Verbose && totalBytes > 0 {
		fmt.Printf("Total size to process: %s\n", formatBytes(totalBytes))
	}

	// Initialize progress tracker
	cm.progressTracker = NewProgressTracker(len(files), totalBytes, cm.config.Verbose)

	// Create worker pool
	workerPool := NewWorkerPool(
		cm.s3Manager.SourceClient,
		cm.s3Manager.TargetClient,
		cm.config.SourceBucket,
		cm.config.TargetBucket,
		cm.config.WorkerCount,
		cm.config.Verbose,
	)

	// Start workers
	workerPool.Start(ctx)

	if cm.config.Verbose {
		fmt.Printf("Started %d workers\n", cm.config.WorkerCount)
	}

	// Start result processor
	var wg sync.WaitGroup
	wg.Add(1)
	go cm.processResults(workerPool.Results(), &wg)

	// Submit jobs
	for i, file := range files {
		job := CopyJob{
			FileItem: file,
			JobID:    i + 1,
		}
		workerPool.SubmitJob(job)
	}

	// Stop workers and wait for completion
	workerPool.Stop()
	wg.Wait()

	// Finish progress tracking
	cm.progressTracker.Finish()

	// Print summary
	cm.progressTracker.PrintSummary()

	// Check if there were any failures
	stats := cm.progressTracker.GetStatistics()
	summary := stats.GetSummary()
	if summary.Failed > 0 {
		return fmt.Errorf("copy operation completed with %d failures", summary.Failed)
	}

	// Run verification if requested
	if cm.config.Verify {
		if cm.config.Verbose {
			fmt.Printf("\nStarting verification of copied files...\n")
		}

		// Recalculate total bytes for verification since we need the actual file sizes
		// The copy operation might have skipped files, so we need fresh size calculation
		totalBytes, err := cm.calculateTotalBytes(ctx, files)
		if err != nil {
			if cm.config.Verbose {
				fmt.Printf("Warning: Could not calculate verification size: %v\n", err)
			}
			totalBytes = 0
		}

		err = cm.runVerificationWithSize(ctx, files, totalBytes)
		if err != nil {
			return fmt.Errorf("verification failed: %w", err)
		}
	}

	return nil
}

// calculateTotalBytes calculates the total bytes to be processed using concurrent workers
func (cm *CopyManager) calculateTotalBytes(ctx context.Context, files []FileItem) (int64, error) {
	if len(files) == 0 {
		return 0, nil
	}

	fmt.Printf("Calculating total size for %d files...\n", len(files))

	// Use full worker count for size calculation - it's just HEAD requests
	workerCount := cm.config.WorkerCount
	if workerCount < 8 {
		workerCount = 8 // Minimum 8 workers for size calculation
	}

	// Create progress bar for size calculation
	sizeBar := NewProgressTracker(len(files), 0, false) // No total bytes yet, not verbose
	sizeBar.bar.Describe("Calculating sizes")

	jobs := make(chan FileItem, workerCount*2)
	results := make(chan SizeResult, workerCount*2)

	// Start workers
	for i := 0; i < workerCount; i++ {
		go func(workerID int) {
			for file := range jobs {
				size, err := cm.getObjectSize(ctx, file.SourceKey)
				results <- SizeResult{
					Size:  size,
					Error: err,
				}
			}
		}(i)
	}

	// Submit jobs
	go func() {
		for _, file := range files {
			jobs <- file
		}
		close(jobs)
	}()

	// Collect results with progress tracking
	var totalBytes int64
	var errors []error

	for i := 0; i < len(files); i++ {
		select {
		case result := <-results:
			if result.Error != nil {
				errors = append(errors, result.Error)
				if len(errors) > 100 { // Stop after too many errors
					sizeBar.Finish()
					return 0, fmt.Errorf("too many errors calculating sizes (first error: %v)", errors[0])
				}
			} else {
				totalBytes += result.Size
			}

			// Update progress
			sizeBar.bar.Add(1)

		case <-time.After(60 * time.Second):
			sizeBar.Finish()
			return 0, fmt.Errorf("timeout calculating file sizes after processing %d/%d files", i, len(files))
		}
	}

	sizeBar.Finish()

	if len(errors) > 0 {
		fmt.Printf("Warning: %d errors occurred while calculating sizes (continuing anyway)\n", len(errors))
		if cm.config.Verbose {
			fmt.Printf("First few errors: %v\n", errors[:min(5, len(errors))])
		}
	}

	return totalBytes, nil
}

// SizeResult represents the result of a size calculation
type SizeResult struct {
	Size  int64
	Error error
}

// min returns the minimum of two integers
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// getObjectSize gets the size of an object from S3 using HeadObject (faster than GetObjectInfo)
func (cm *CopyManager) getObjectSize(ctx context.Context, key string) (int64, error) {
	input := &s3.HeadObjectInput{
		Bucket: aws.String(cm.config.SourceBucket),
		Key:    aws.String(key),
	}

	result, err := cm.s3Manager.SourceClient.HeadObject(ctx, input)
	if err != nil {
		// Check if it's a "not found" error
		if isNotFoundError(err) {
			return 0, nil // Object doesn't exist, size is 0
		}
		return 0, fmt.Errorf("failed to get object size for %s: %w", key, err)
	}

	if result.ContentLength == nil {
		return 0, nil
	}

	return *result.ContentLength, nil
}

// printVerificationSummary prints a custom verification summary
func (cm *CopyManager) printVerificationSummary(tracker *ProgressTracker) {
	stats := tracker.GetStatistics()
	summary := stats.GetSummary()

	fmt.Println("============================================================")
	fmt.Println("VERIFICATION OPERATION SUMMARY")
	fmt.Println("============================================================")
	fmt.Printf("Total files processed: %d\n", summary.TotalFiles)
	fmt.Printf("Files verified (match): %d\n", summary.Copied) // "Copied" represents successful verifications
	fmt.Printf("Files skipped:         %d\n", summary.Skipped)
	fmt.Printf("Files failed:          %d\n", summary.Failed)

	if summary.TotalBytes > 0 {
		fmt.Printf("Total bytes verified:  %s\n", formatBytes(summary.BytesCopied))
	}

	fmt.Printf("Duration:              %v\n", summary.Duration)

	if summary.Duration > 0 {
		bytesPerSec := float64(summary.BytesCopied) / summary.Duration.Seconds()
		fmt.Printf("Average speed:         %s\n", formatBandwidth(bytesPerSec))
	}

	if len(summary.FailedFiles) > 0 {
		fmt.Printf("\nFailed files:\n")
		for _, file := range summary.FailedFiles {
			if file != "" { // Only print non-empty file names
				fmt.Printf("  - %s\n", file)
			}
		}
	}
	fmt.Println("============================================================")
}

// processResults processes copy results from workers
func (cm *CopyManager) processResults(results <-chan CopyResult, wg *sync.WaitGroup) {
	defer wg.Done()

	for result := range results {
		// Update progress
		cm.progressTracker.Update(result)

		// Log verbose information
		if cm.config.Verbose {
			if result.Success {
				if result.Skipped {
					fmt.Printf("Job %d: SKIPPED %s (%s)\n",
						result.JobID, result.FileItem.RelativePath, result.Reason)
				} else {
					fmt.Printf("Job %d: COPIED %s (%s, %s)\n",
						result.JobID, result.FileItem.RelativePath,
						formatBytes(result.BytesCopied), result.Reason)
				}
			} else {
				fmt.Printf("Job %d: FAILED %s (%v)\n",
					result.JobID, result.FileItem.RelativePath, result.Error)
			}
		}
	}
}

// runVerificationWithSize runs verification on all files using a known total size
func (cm *CopyManager) runVerificationWithSize(ctx context.Context, files []FileItem, copyTotalBytes int64) error {
	// Double the bytes since we download both source and target
	verificationTotalBytes := copyTotalBytes * 2

	if cm.config.Verbose && verificationTotalBytes > 0 {
		fmt.Printf("Total verification size (source + target): %s\n", formatBytes(verificationTotalBytes))
	}

	// Create verification progress tracker
	verifyTracker := NewProgressTracker(len(files), verificationTotalBytes, cm.config.Verbose)

	// Create verification worker pool
	verifyPool := NewVerifyWorkerPool(
		cm.s3Manager.SourceClient,
		cm.s3Manager.TargetClient,
		cm.config.SourceBucket,
		cm.config.TargetBucket,
		cm.config.WorkerCount,
		cm.config.Verbose,
	)

	// Start verification workers
	verifyPool.Start(ctx)

	if cm.config.Verbose {
		fmt.Printf("Started %d verification workers\n", cm.config.WorkerCount)
	}

	// Start result processor
	var wg sync.WaitGroup
	wg.Add(1)
	go cm.processVerifyResults(verifyPool.Results(), verifyTracker, &wg)

	// Submit verification jobs
	for i, file := range files {
		// Create a copy of the FileItem to avoid any reference issues
		fileCopy := FileItem{
			RelativePath: file.RelativePath,
			SourceKey:    file.SourceKey,
			TargetKey:    file.TargetKey,
		}

		// Debug: Log the first few files to see what we're processing
		if i < 3 && cm.config.Verbose {
			fmt.Printf("Submitting verification job %d: RelativePath='%s', SourceKey='%s', TargetKey='%s'\n",
				i+1, fileCopy.RelativePath, fileCopy.SourceKey, fileCopy.TargetKey)
		}

		job := VerifyJob{
			FileItem: fileCopy,
			JobID:    i + 1,
		}
		verifyPool.SubmitJob(job)
	}

	// Stop workers and wait for completion
	verifyPool.Stop()
	wg.Wait()

	// Finish progress tracking
	verifyTracker.Finish()

	// Print verification summary
	fmt.Println("\nVERIFICATION RESULTS:")
	cm.printVerificationSummary(verifyTracker)

	// Check for verification failures
	stats := verifyTracker.GetStatistics()
	summary := stats.GetSummary()
	if summary.Failed > 0 {
		return fmt.Errorf("verification completed with %d failures", summary.Failed)
	}

	return nil
}

// processVerifyResults processes verification results
func (cm *CopyManager) processVerifyResults(results <-chan VerifyResult, tracker *ProgressTracker, wg *sync.WaitGroup) {
	defer wg.Done()

	for result := range results {
		// Convert verify result to copy result for progress tracking
		copyResult := CopyResult{
			JobID:       result.JobID,
			FileItem:    result.FileItem,
			Success:     result.Success,
			Error:       result.Error,
			Reason:      result.Reason,
			BytesCopied: result.BytesRead, // Use bytes read for bandwidth calculation
		}

		// Update progress
		tracker.Update(copyResult)

		// Print verification failures immediately
		if !result.Success {
			relativePath := result.FileItem.RelativePath
			sourceKey := result.FileItem.SourceKey
			targetKey := result.FileItem.TargetKey

			if relativePath == "" {
				relativePath = "<empty>"
			}
			if sourceKey == "" {
				sourceKey = "<empty>"
			}
			if targetKey == "" {
				targetKey = "<empty>"
			}

			fmt.Printf("\n❌ VERIFICATION FAILED: %s\n", relativePath)
			fmt.Printf("   Source Key: %s\n", sourceKey)
			fmt.Printf("   Target Key: %s\n", targetKey)
			if result.SourceETag != "" {
				fmt.Printf("   Source ETag: %s\n", result.SourceETag)
			}
			if result.TargetETag != "" {
				fmt.Printf("   Target ETag: %s\n", result.TargetETag)
			}
			if result.SourceSHA1 != "" {
				fmt.Printf("   Source SHA1: %s\n", result.SourceSHA1)
			}
			if result.TargetSHA1 != "" {
				fmt.Printf("   Target SHA1: %s\n", result.TargetSHA1)
			}
			if result.Error != nil {
				fmt.Printf("   Error: %v\n", result.Error)
			}
			fmt.Printf("   Reason: %s\n\n", result.Reason)
		}

		// Log verbose information for successes
		if cm.config.Verbose && result.Success {
			fmt.Printf("✅ Verify %d: MATCH %s (SHA1: %s)\n",
				result.JobID, result.FileItem.RelativePath, result.SourceSHA1)
		}
	}
}
