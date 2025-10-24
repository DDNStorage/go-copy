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
	"path/filepath"
	"testing"
)

func TestParseRemoteSpec(t *testing.T) {
	tests := []struct {
		spec           string
		expectedRemote string
		expectedBucket string
		expectedPath   string
		expectError    bool
	}{
		{"myremote:mybucket", "myremote", "mybucket", "", false},
		{"myremote:mybucket/path/to/file", "myremote", "mybucket", "path/to/file", false},
		{"myremote:mybucket/", "myremote", "mybucket", "", false},
		{"remote-with-dash:bucket-name/deep/path/file.txt", "remote-with-dash", "bucket-name", "deep/path/file.txt", false},
		{"invalid-spec", "", "", "", true},
		{":bucket", "", "", "", true},
		{"remote:", "", "", "", true},
	}

	for _, test := range tests {
		t.Run(test.spec, func(t *testing.T) {
			remote, bucket, path, err := ParseRemoteSpec(test.spec)

			if test.expectError {
				if err == nil {
					t.Errorf("Expected error for spec '%s', but got none", test.spec)
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error for spec '%s': %v", test.spec, err)
				return
			}

			if remote != test.expectedRemote {
				t.Errorf("Expected remote '%s', got '%s'", test.expectedRemote, remote)
			}

			if bucket != test.expectedBucket {
				t.Errorf("Expected bucket '%s', got '%s'", test.expectedBucket, bucket)
			}

			if path != test.expectedPath {
				t.Errorf("Expected path '%s', got '%s'", test.expectedPath, path)
			}
		})
	}
}

func TestLoadRcloneConfig(t *testing.T) {
	// Create a temporary config file for testing
	tempDir := t.TempDir()
	configDir := filepath.Join(tempDir, ".config", "rclone")
	err := os.MkdirAll(configDir, 0755)
	if err != nil {
		t.Fatalf("Failed to create config directory: %v", err)
	}

	configFile := filepath.Join(configDir, "rclone.conf")
	configContent := `[testremote]
type = s3
access_key_id = AKIAIOSFODNN7EXAMPLE
secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY
region = us-west-2
endpoint = https://s3.example.com
no_check_certificate = true

[anotherremote]
type = s3
access_key_id = AKIAI44QH8DHBEXAMPLE
secret_access_key = je7MtGbClwBF/2Zp9Utk/h3yCo8nvbEXAMPLEKEY
region = eu-west-1
`

	err = os.WriteFile(configFile, []byte(configContent), 0644)
	if err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	// Temporarily change HOME directory
	originalHome := os.Getenv("HOME")
	os.Setenv("HOME", tempDir)
	defer os.Setenv("HOME", originalHome)

	// Test loading existing remote
	config, err := LoadRcloneConfig("testremote")
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	if config.AccessKeyID != "AKIAIOSFODNN7EXAMPLE" {
		t.Errorf("Expected access key 'AKIAIOSFODNN7EXAMPLE', got '%s'", config.AccessKeyID)
	}

	if config.SecretAccessKey != "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY" {
		t.Errorf("Expected secret key 'wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY', got '%s'", config.SecretAccessKey)
	}

	if config.Region != "us-west-2" {
		t.Errorf("Expected region 'us-west-2', got '%s'", config.Region)
	}

	if config.Endpoint != "https://s3.example.com" {
		t.Errorf("Expected endpoint 'https://s3.example.com', got '%s'", config.Endpoint)
	}

	if !config.NoCheckCertificate {
		t.Errorf("Expected no_check_certificate to be true")
	}

	// Test loading non-existent remote
	_, err = LoadRcloneConfig("nonexistent")
	if err == nil {
		t.Errorf("Expected error for non-existent remote")
	}
}
