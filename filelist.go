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
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileItem represents a file to be copied
type FileItem struct {
	RelativePath string // Path relative to the source/target base path
	SourceKey    string // Full S3 key for source
	TargetKey    string // Full S3 key for target
}

// LoadFileList loads the list of files from the specified file
func LoadFileList(filesFromPath, sourcePath, targetPath string) ([]FileItem, error) {
	file, err := os.Open(filesFromPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open files-from file '%s': %w", filesFromPath, err)
	}
	defer file.Close()

	var files []FileItem
	scanner := bufio.NewScanner(file)
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())

		// Skip empty lines and comments
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Validate the file path
		if err := validateFilePath(line); err != nil {
			return nil, fmt.Errorf("invalid file path at line %d: %w", lineNum, err)
		}

		// Create file item
		fileItem := FileItem{
			RelativePath: line,
			SourceKey:    buildS3Key(sourcePath, line),
			TargetKey:    buildS3Key(targetPath, line),
		}

		files = append(files, fileItem)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading files-from file: %w", err)
	}

	if len(files) == 0 {
		return nil, fmt.Errorf("no valid files found in '%s'", filesFromPath)
	}

	return files, nil
}

// validateFilePath validates that a file path is acceptable
func validateFilePath(path string) error {
	if path == "" {
		return fmt.Errorf("empty file path")
	}

	// Check for absolute paths (not allowed)
	if filepath.IsAbs(path) {
		return fmt.Errorf("absolute paths not allowed: %s", path)
	}

	// Check for path traversal attempts
	if strings.Contains(path, "..") {
		return fmt.Errorf("path traversal not allowed: %s", path)
	}

	// Check for invalid characters (basic validation)
	if strings.ContainsAny(path, "\x00\r\n") {
		return fmt.Errorf("invalid characters in path: %s", path)
	}

	return nil
}

// buildS3Key constructs an S3 key by joining base path and relative path
func buildS3Key(basePath, relativePath string) string {
	// Normalize paths to use forward slashes
	basePath = strings.ReplaceAll(basePath, "\\", "/")
	relativePath = strings.ReplaceAll(relativePath, "\\", "/")

	// Remove leading slash from relative path if present
	relativePath = strings.TrimPrefix(relativePath, "/")

	// If base path is empty, just return the relative path
	if basePath == "" {
		return relativePath
	}

	// Remove trailing slash from base path
	basePath = strings.TrimSuffix(basePath, "/")

	// Join with a single slash
	return basePath + "/" + relativePath
}
