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
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// ObjectInfo represents metadata about an S3 object
type ObjectInfo struct {
	Key         string
	ETag        string
	Size        int64
	Exists      bool
	IsMultipart bool
	SHA1Hash    string // Only computed when needed for multipart comparison
}

// ComparisonResult indicates whether a copy is needed
type ComparisonResult struct {
	NeedsCopy bool
	Reason    string
}

// GetObjectInfo retrieves metadata for an S3 object
func GetObjectInfo(ctx context.Context, client *s3.Client, bucket, key string) (*ObjectInfo, error) {
	input := &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}

	result, err := client.HeadObject(ctx, input)
	if err != nil {
		// Check if object doesn't exist
		var notFound *types.NotFound
		if errors.As(err, &notFound) {
			return &ObjectInfo{
				Key:    key,
				Exists: false,
			}, nil
		}
		return nil, fmt.Errorf("failed to get object info for %s: %w", key, err)
	}

	etag := strings.Trim(aws.ToString(result.ETag), "\"")
	isMultipart := strings.Contains(etag, "-")

	return &ObjectInfo{
		Key:         key,
		ETag:        etag,
		Size:        aws.ToInt64(result.ContentLength),
		Exists:      true,
		IsMultipart: isMultipart,
	}, nil
}

// CompareObjects determines if a copy is needed by comparing source and target objects
func CompareObjects(ctx context.Context, srcClient, tgtClient *s3.Client, srcBucket, tgtBucket string, fileItem FileItem) (*ComparisonResult, error) {
	// Get source object info
	srcInfo, err := GetObjectInfo(ctx, srcClient, srcBucket, fileItem.SourceKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get source object info: %w", err)
	}

	if !srcInfo.Exists {
		return &ComparisonResult{
			NeedsCopy: false,
			Reason:    "source object does not exist",
		}, nil
	}

	// Get target object info
	tgtInfo, err := GetObjectInfo(ctx, tgtClient, tgtBucket, fileItem.TargetKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get target object info: %w", err)
	}

	if !tgtInfo.Exists {
		return &ComparisonResult{
			NeedsCopy: true,
			Reason:    "target object does not exist",
		}, nil
	}

	// Compare sizes first (quick check)
	if srcInfo.Size != tgtInfo.Size {
		return &ComparisonResult{
			NeedsCopy: true,
			Reason:    fmt.Sprintf("size mismatch (source: %d, target: %d)", srcInfo.Size, tgtInfo.Size),
		}, nil
	}

	// If neither is multipart, compare ETags directly
	if !srcInfo.IsMultipart && !tgtInfo.IsMultipart {
		if srcInfo.ETag == tgtInfo.ETag {
			return &ComparisonResult{
				NeedsCopy: false,
				Reason:    "ETags match",
			}, nil
		} else {
			return &ComparisonResult{
				NeedsCopy: true,
				Reason:    "ETags differ",
			}, nil
		}
	}

	// If source is multipart, we need to compute SHA1 hash for comparison
	if srcInfo.IsMultipart {
		srcSHA1, err := computeObjectSHA1(ctx, srcClient, srcBucket, fileItem.SourceKey)
		if err != nil {
			return nil, fmt.Errorf("failed to compute source SHA1: %w", err)
		}
		srcInfo.SHA1Hash = srcSHA1

		tgtSHA1, err := computeObjectSHA1(ctx, tgtClient, tgtBucket, fileItem.TargetKey)
		if err != nil {
			return nil, fmt.Errorf("failed to compute target SHA1: %w", err)
		}
		tgtInfo.SHA1Hash = tgtSHA1

		if srcSHA1 == tgtSHA1 {
			return &ComparisonResult{
				NeedsCopy: false,
				Reason:    "SHA1 hashes match (multipart)",
			}, nil
		} else {
			return &ComparisonResult{
				NeedsCopy: true,
				Reason:    "SHA1 hashes differ (multipart)",
			}, nil
		}
	}

	// Target is multipart but source is not - need to compare SHA1
	tgtSHA1, err := computeObjectSHA1(ctx, tgtClient, tgtBucket, fileItem.TargetKey)
	if err != nil {
		return nil, fmt.Errorf("failed to compute target SHA1: %w", err)
	}

	srcSHA1, err := computeObjectSHA1(ctx, srcClient, srcBucket, fileItem.SourceKey)
	if err != nil {
		return nil, fmt.Errorf("failed to compute source SHA1: %w", err)
	}

	if srcSHA1 == tgtSHA1 {
		return &ComparisonResult{
			NeedsCopy: false,
			Reason:    "SHA1 hashes match (target multipart)",
		}, nil
	} else {
		return &ComparisonResult{
			NeedsCopy: true,
			Reason:    "SHA1 hashes differ (target multipart)",
		}, nil
	}
}

// computeObjectSHA1 downloads an object and computes its SHA1 hash
func computeObjectSHA1(ctx context.Context, client *s3.Client, bucket, key string) (string, error) {
	input := &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}

	result, err := client.GetObject(ctx, input)
	if err != nil {
		return "", fmt.Errorf("failed to get object %s: %w", key, err)
	}
	defer result.Body.Close()

	hasher := sha1.New()
	_, err = io.Copy(hasher, result.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read object %s: %w", key, err)
	}

	return fmt.Sprintf("%x", hasher.Sum(nil)), nil
}
