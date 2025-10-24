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

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// CopyJob represents a single copy operation
type CopyJob struct {
	FileItem FileItem
	JobID    int
}

// CopyResult represents the result of a copy operation
type CopyResult struct {
	JobID       int
	FileItem    FileItem
	Success     bool
	Skipped     bool
	Error       error
	Reason      string
	BytesCopied int64
}

// WorkerPool manages concurrent copy operations
type WorkerPool struct {
	srcClient   *s3.Client
	tgtClient   *s3.Client
	srcBucket   string
	tgtBucket   string
	workerCount int
	verbose     bool

	jobs    chan CopyJob
	results chan CopyResult
	wg      sync.WaitGroup
}

// NewWorkerPool creates a new worker pool
func NewWorkerPool(srcClient, tgtClient *s3.Client, srcBucket, tgtBucket string, workerCount int, verbose bool) *WorkerPool {
	return &WorkerPool{
		srcClient:   srcClient,
		tgtClient:   tgtClient,
		srcBucket:   srcBucket,
		tgtBucket:   tgtBucket,
		workerCount: workerCount,
		verbose:     verbose,
		jobs:        make(chan CopyJob, workerCount*2), // Buffer for better throughput
		results:     make(chan CopyResult, workerCount*2),
	}
}

// Start starts the worker pool
func (wp *WorkerPool) Start(ctx context.Context) {
	for i := 0; i < wp.workerCount; i++ {
		wp.wg.Add(1)
		go wp.worker(ctx, i)
	}
}

// Stop stops the worker pool and waits for all workers to finish
func (wp *WorkerPool) Stop() {
	close(wp.jobs)
	wp.wg.Wait()
	close(wp.results)
}

// SubmitJob submits a job to the worker pool
func (wp *WorkerPool) SubmitJob(job CopyJob) {
	wp.jobs <- job
}

// Results returns the results channel
func (wp *WorkerPool) Results() <-chan CopyResult {
	return wp.results
}

// worker is the main worker function
func (wp *WorkerPool) worker(ctx context.Context, workerID int) {
	defer wp.wg.Done()

	for job := range wp.jobs {
		if wp.verbose {
			fmt.Printf("Worker %d processing job %d: %s\n", workerID, job.JobID, job.FileItem.RelativePath)
		}

		result := wp.processJob(ctx, job)
		wp.results <- result
	}
}

// processJob processes a single copy job
func (wp *WorkerPool) processJob(ctx context.Context, job CopyJob) CopyResult {
	result := CopyResult{
		JobID:    job.JobID,
		FileItem: job.FileItem,
	}

	// First, compare objects to see if copy is needed
	comparison, err := CompareObjects(ctx, wp.srcClient, wp.tgtClient, wp.srcBucket, wp.tgtBucket, job.FileItem)
	if err != nil {
		result.Error = fmt.Errorf("comparison failed: %w", err)
		return result
	}

	if !comparison.NeedsCopy {
		result.Skipped = true
		result.Reason = comparison.Reason
		result.Success = true
		return result
	}

	// Perform the copy
	bytesCopied, err := wp.copyObject(ctx, job.FileItem)
	if err != nil {
		result.Error = fmt.Errorf("copy failed: %w", err)
		return result
	}

	result.Success = true
	result.BytesCopied = bytesCopied
	result.Reason = "copied successfully"
	return result
}

// copyObject performs the actual S3 copy operation
func (wp *WorkerPool) copyObject(ctx context.Context, fileItem FileItem) (int64, error) {
	// Get the source object
	getInput := &s3.GetObjectInput{
		Bucket: aws.String(wp.srcBucket),
		Key:    aws.String(fileItem.SourceKey),
	}

	getResult, err := wp.srcClient.GetObject(ctx, getInput)
	if err != nil {
		return 0, fmt.Errorf("failed to get source object: %w", err)
	}
	defer getResult.Body.Close()

	// Put the object to target
	putInput := &s3.PutObjectInput{
		Bucket:        aws.String(wp.tgtBucket),
		Key:           aws.String(fileItem.TargetKey),
		Body:          getResult.Body,
		ContentLength: getResult.ContentLength, // Explicitly set Content-Length to avoid chunked encoding
	}

	// Copy metadata if available
	if getResult.ContentType != nil {
		putInput.ContentType = getResult.ContentType
	}
	if getResult.ContentLanguage != nil {
		putInput.ContentLanguage = getResult.ContentLanguage
	}
	if getResult.CacheControl != nil {
		putInput.CacheControl = getResult.CacheControl
	}
	if getResult.ContentDisposition != nil {
		putInput.ContentDisposition = getResult.ContentDisposition
	}

	_, err = wp.tgtClient.PutObject(ctx, putInput)
	if err != nil {
		return 0, fmt.Errorf("failed to put target object: %w", err)
	}

	return aws.ToInt64(getResult.ContentLength), nil
}
