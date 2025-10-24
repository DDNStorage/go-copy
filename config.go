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
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/ini.v1"
)

// RcloneConfig represents the configuration for an S3 remote
type RcloneConfig struct {
	AccessKeyID        string
	SecretAccessKey    string
	NoCheckCertificate bool
	Endpoint           string
	Region             string
}

// Equals compares two RcloneConfig instances for equality
func (r *RcloneConfig) Equals(other *RcloneConfig) bool {
	if r == nil || other == nil {
		return r == other
	}
	return r.AccessKeyID == other.AccessKeyID &&
		r.SecretAccessKey == other.SecretAccessKey &&
		r.NoCheckCertificate == other.NoCheckCertificate &&
		r.Endpoint == other.Endpoint &&
		r.Region == other.Region
}

// LoadRcloneConfig loads configuration from ~/.config/rclone/rclone.conf
func LoadRcloneConfig(remoteName string) (*RcloneConfig, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get user home directory: %w", err)
	}

	configPath := filepath.Join(homeDir, ".config", "rclone", "rclone.conf")

	// Check if config file exists
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("rclone config file not found at %s", configPath)
	}

	cfg, err := ini.Load(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load rclone config: %w", err)
	}

	section, err := cfg.GetSection(remoteName)
	if err != nil {
		return nil, fmt.Errorf("remote '%s' not found in rclone config", remoteName)
	}

	config := &RcloneConfig{}

	// Read required fields
	if key, err := section.GetKey("access_key_id"); err == nil {
		config.AccessKeyID = key.String()
	} else {
		return nil, fmt.Errorf("access_key_id not found for remote '%s'", remoteName)
	}

	if key, err := section.GetKey("secret_access_key"); err == nil {
		config.SecretAccessKey = key.String()
	} else {
		return nil, fmt.Errorf("secret_access_key not found for remote '%s'", remoteName)
	}

	// Read optional fields
	if key, err := section.GetKey("no_check_certificate"); err == nil {
		config.NoCheckCertificate = key.MustBool(false)
	}

	if key, err := section.GetKey("endpoint"); err == nil {
		config.Endpoint = key.String()
	}

	if key, err := section.GetKey("region"); err == nil {
		config.Region = key.String()
	} else {
		config.Region = "us-east-1" // Default region
	}

	return config, nil
}

// ParseRemoteSpec parses a remote specification like "config:bucket/path"
func ParseRemoteSpec(spec string) (remoteName, bucket, path string, err error) {
	// Find the colon separator
	colonIndex := -1
	for i, char := range spec {
		if char == ':' {
			colonIndex = i
			break
		}
	}

	if colonIndex == -1 {
		return "", "", "", fmt.Errorf("invalid remote specification '%s': missing colon", spec)
	}

	remoteName = spec[:colonIndex]
	remaining := spec[colonIndex+1:]

	// Find the first slash to separate bucket from path
	slashIndex := -1
	for i, char := range remaining {
		if char == '/' {
			slashIndex = i
			break
		}
	}

	if slashIndex == -1 {
		// No path, just bucket
		bucket = remaining
		path = ""
	} else {
		bucket = remaining[:slashIndex]
		path = remaining[slashIndex+1:]
	}

	if remoteName == "" {
		return "", "", "", fmt.Errorf("invalid remote specification '%s': empty remote name", spec)
	}

	if bucket == "" {
		return "", "", "", fmt.Errorf("invalid remote specification '%s': empty bucket name", spec)
	}

	return remoteName, bucket, path, nil
}
