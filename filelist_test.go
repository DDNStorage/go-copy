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
	"os"
	"testing"
)

func TestValidateFilePath(t *testing.T) {
	tests := []struct {
		path        string
		expectError bool
	}{
		{"valid/path/file.txt", false},
		{"file.txt", false},
		{"path/to/file", false},
		{"", true},               // empty path
		{"/absolute/path", true}, // absolute path
		{"../parent/file", true}, // path traversal
		{"path/../file", true},   // path traversal
		{"file\x00name", true},   // null character
		{"file\rname", true},     // carriage return
		{"file\nname", true},     // newline
	}

	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			err := validateFilePath(test.path)

			if test.expectError {
				if err == nil {
					t.Errorf("Expected error for path '%s', but got none", test.path)
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error for path '%s': %v", test.path, err)
				}
			}
		})
	}
}

func TestBuildS3Key(t *testing.T) {
	tests := []struct {
		basePath     string
		relativePath string
		expected     string
	}{
		{"", "file.txt", "file.txt"},
		{"base", "file.txt", "base/file.txt"},
		{"base/", "file.txt", "base/file.txt"},
		{"base", "/file.txt", "base/file.txt"},
		{"base/path", "sub/file.txt", "base/path/sub/file.txt"},
		{"base\\path", "sub\\file.txt", "base/path/sub/file.txt"}, // Windows paths
	}

	for _, test := range tests {
		t.Run(test.basePath+"_"+test.relativePath, func(t *testing.T) {
			result := buildS3Key(test.basePath, test.relativePath)
			if result != test.expected {
				t.Errorf("Expected '%s', got '%s'", test.expected, result)
			}
		})
	}
}

func TestLoadFileList(t *testing.T) {
	// Create a temporary file list
	tempFile, err := os.CreateTemp("", "filelist_*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tempFile.Name())

	fileListContent := `# This is a comment
file1.txt
path/to/file2.txt

# Another comment
deep/path/file3.txt
`

	_, err = tempFile.WriteString(fileListContent)
	if err != nil {
		t.Fatalf("Failed to write to temp file: %v", err)
	}
	tempFile.Close()

	// Test loading file list
	files, err := LoadFileList(tempFile.Name(), "source", "target")
	if err != nil {
		t.Fatalf("Failed to load file list: %v", err)
	}

	expectedFiles := []struct {
		relativePath string
		sourceKey    string
		targetKey    string
	}{
		{"file1.txt", "source/file1.txt", "target/file1.txt"},
		{"path/to/file2.txt", "source/path/to/file2.txt", "target/path/to/file2.txt"},
		{"deep/path/file3.txt", "source/deep/path/file3.txt", "target/deep/path/file3.txt"},
	}

	if len(files) != len(expectedFiles) {
		t.Fatalf("Expected %d files, got %d", len(expectedFiles), len(files))
	}

	for i, expected := range expectedFiles {
		if files[i].RelativePath != expected.relativePath {
			t.Errorf("File %d: expected relative path '%s', got '%s'",
				i, expected.relativePath, files[i].RelativePath)
		}
		if files[i].SourceKey != expected.sourceKey {
			t.Errorf("File %d: expected source key '%s', got '%s'",
				i, expected.sourceKey, files[i].SourceKey)
		}
		if files[i].TargetKey != expected.targetKey {
			t.Errorf("File %d: expected target key '%s', got '%s'",
				i, expected.targetKey, files[i].TargetKey)
		}
	}
}
