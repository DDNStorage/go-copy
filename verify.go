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
	"crypto/sha1"
	"fmt"
	"io"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// VerifyJob represents a single verification operation
type VerifyJob struct {
	FileItem FileItem
	JobID    int
}

// VerifyResult represents the result of a verification operation
type VerifyResult struct {
	JobID      int
	FileItem   FileItem
	Success    bool
	Error      error
	Reason     string
	SourceSHA1 string
	TargetSHA1 string
	SourceETag string
	TargetETag string
	BytesRead  int64
}

// VerifyWorkerPool manages concurrent verification operations
type VerifyWorkerPool struct {
	srcClient   *s3.Client
	tgtClient   *s3.Client
	srcBucket   string
	tgtBucket   string
	workerCount int
	verbose     bool

	jobs    chan VerifyJob
	results chan VerifyResult
	wg      sync.WaitGroup
}

// NewVerifyWorkerPool creates a new verification worker pool
func NewVerifyWorkerPool(srcClient, tgtClient *s3.Client, srcBucket, tgtBucket string, workerCount int, verbose bool) *VerifyWorkerPool {
	return &VerifyWorkerPool{
		srcClient:   srcClient,
		tgtClient:   tgtClient,
		srcBucket:   srcBucket,
		tgtBucket:   tgtBucket,
		workerCount: workerCount,
		verbose:     verbose,
		jobs:        make(chan VerifyJob, workerCount*2),
		results:     make(chan VerifyResult, workerCount*2),
	}
}

// Start starts the verification worker pool
func (vwp *VerifyWorkerPool) Start(ctx context.Context) {
	for i := 0; i < vwp.workerCount; i++ {
		vwp.wg.Add(1)
		go vwp.worker(ctx, i)
	}
}

// Stop stops the verification worker pool
func (vwp *VerifyWorkerPool) Stop() {
	close(vwp.jobs)
	vwp.wg.Wait()
	close(vwp.results)
}

// SubmitJob submits a verification job
func (vwp *VerifyWorkerPool) SubmitJob(job VerifyJob) {
	vwp.jobs <- job
}

// Results returns the results channel
func (vwp *VerifyWorkerPool) Results() <-chan VerifyResult {
	return vwp.results
}

// worker is the main verification worker function
func (vwp *VerifyWorkerPool) worker(ctx context.Context, workerID int) {
	defer vwp.wg.Done()

	for job := range vwp.jobs {
		// Debug: Check what we received
		if job.FileItem.RelativePath == "" || job.FileItem.SourceKey == "" || job.FileItem.TargetKey == "" {
			fmt.Printf("ERROR: Worker %d received invalid FileItem for job %d: RelativePath='%s', SourceKey='%s', TargetKey='%s'\n",
				workerID, job.JobID, job.FileItem.RelativePath, job.FileItem.SourceKey, job.FileItem.TargetKey)
		}

		if vwp.verbose {
			fmt.Printf("Verify worker %d processing job %d: %s\n", workerID, job.JobID, job.FileItem.RelativePath)
		}

		result := vwp.processVerifyJob(ctx, job)
		vwp.results <- result
	}
}

// processVerifyJob processes a single verification job
func (vwp *VerifyWorkerPool) processVerifyJob(ctx context.Context, job VerifyJob) VerifyResult {
	result := VerifyResult{
		JobID:    job.JobID,
		FileItem: job.FileItem,
	}

	// Check if both objects exist first
	srcExists, err := vwp.objectExists(ctx, vwp.srcClient, vwp.srcBucket, job.FileItem.SourceKey)
	if err != nil {
		result.Error = fmt.Errorf("failed to check source object existence: %w", err)
		return result
	}

	if !srcExists {
		result.Error = fmt.Errorf("source object does not exist")
		return result
	}

	tgtExists, err := vwp.objectExists(ctx, vwp.tgtClient, vwp.tgtBucket, job.FileItem.TargetKey)
	if err != nil {
		result.Error = fmt.Errorf("failed to check target object existence: %w", err)
		return result
	}

	if !tgtExists {
		result.Error = fmt.Errorf("target object does not exist")
		return result
	}

	// Get source object info (including ETag)
	srcInfo, err := GetObjectInfo(ctx, vwp.srcClient, vwp.srcBucket, job.FileItem.SourceKey)
	if err != nil {
		result.Error = fmt.Errorf("failed to get source object info: %w", err)
		return result
	}
	result.SourceETag = srcInfo.ETag

	// Get target object info (including ETag)
	tgtInfo, err := GetObjectInfo(ctx, vwp.tgtClient, vwp.tgtBucket, job.FileItem.TargetKey)
	if err != nil {
		result.Error = fmt.Errorf("failed to get target object info: %w", err)
		return result
	}
	result.TargetETag = tgtInfo.ETag

	// Download and compute SHA1 for source object
	srcSHA1, srcBytes, err := vwp.computeObjectSHA1(ctx, vwp.srcClient, vwp.srcBucket, job.FileItem.SourceKey)
	if err != nil {
		result.Error = fmt.Errorf("failed to compute source SHA1: %w", err)
		return result
	}
	result.SourceSHA1 = srcSHA1

	// Download and compute SHA1 for target object
	tgtSHA1, tgtBytes, err := vwp.computeObjectSHA1(ctx, vwp.tgtClient, vwp.tgtBucket, job.FileItem.TargetKey)
	if err != nil {
		result.Error = fmt.Errorf("failed to compute target SHA1: %w", err)
		return result
	}
	result.TargetSHA1 = tgtSHA1
	result.BytesRead = srcBytes + tgtBytes

	// Compare SHA1 hashes
	if srcSHA1 == tgtSHA1 {
		result.Success = true
		result.Reason = "SHA1 hashes match"
	} else {
		result.Error = fmt.Errorf("SHA1 mismatch: source=%s, target=%s", srcSHA1, tgtSHA1)
		result.Reason = "SHA1 hashes differ"
	}

	return result
}

// objectExists checks if an object exists in S3
func (vwp *VerifyWorkerPool) objectExists(ctx context.Context, client *s3.Client, bucket, key string) (bool, error) {
	_, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		// Check if it's a "not found" error
		if isNotFoundError(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// computeObjectSHA1 downloads an object and computes its SHA1 hash
func (vwp *VerifyWorkerPool) computeObjectSHA1(ctx context.Context, client *s3.Client, bucket, key string) (string, int64, error) {
	input := &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}

	result, err := client.GetObject(ctx, input)
	if err != nil {
		return "", 0, fmt.Errorf("failed to get object %s: %w", key, err)
	}
	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {
			fmt.Printf("failed to close object body: %v", err)
		}
	}(result.Body)

	hasher := sha1.New()
	bytesRead, err := io.Copy(hasher, result.Body)
	if err != nil {
		return "", 0, fmt.Errorf("failed to read object %s: %w", key, err)
	}

	return fmt.Sprintf("%x", hasher.Sum(nil)), bytesRead, nil
}

// isNotFoundError checks if an error is a "not found" error
func isNotFoundError(err error) bool {
	// This is a simplified check - in practice you might want to check for specific AWS error types
	return err != nil && (err.Error() == "NotFound" ||
		err.Error() == "NoSuchKey" ||
		err.Error() == "404")
}
