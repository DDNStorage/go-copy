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
	"testing"
	"time"
)

func TestFormatBandwidth(t *testing.T) {
	tests := []struct {
		bytesPerSec float64
		expected    string
	}{
		{0, "0 B/s"},
		{512, "512 B/s"},
		{1024, "1.00 KiB/s"},
		{1536, "1.50 KiB/s"},
		{10240, "10.0 KiB/s"},
		{102400, "100 KiB/s"},
		{1048576, "1.00 MiB/s"},
		{1572864, "1.50 MiB/s"},
		{10485760, "10.0 MiB/s"},
		{104857600, "100 MiB/s"},
		{1073741824, "1.00 GiB/s"},
		{1610612736, "1.50 GiB/s"},
		{10737418240, "10.0 GiB/s"},
	}

	for _, test := range tests {
		t.Run(test.expected, func(t *testing.T) {
			result := formatBandwidth(test.bytesPerSec)
			if result != test.expected {
				t.Errorf("formatBandwidth(%.0f) = %s, expected %s", test.bytesPerSec, result, test.expected)
			}
		})
	}
}

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		bytes    int64
		expected string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1048576, "1.0 MB"},
		{1073741824, "1.0 GB"},
	}

	for _, test := range tests {
		t.Run(test.expected, func(t *testing.T) {
			result := formatBytes(test.bytes)
			if result != test.expected {
				t.Errorf("formatBytes(%d) = %s, expected %s", test.bytes, result, test.expected)
			}
		})
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		duration time.Duration
		expected string
	}{
		{0, "--"},
		{-5 * time.Second, "--"},
		{30 * time.Second, "30s"},
		{90 * time.Second, "1m30s"},
		{3661 * time.Second, "1h1m"},   // 1 hour, 1 minute, 1 second
		{7200 * time.Second, "2h0m"},   // 2 hours exactly
		{90061 * time.Second, "1d1h"},  // 1 day, 1 hour, 1 minute, 1 second
		{172800 * time.Second, "2d0h"}, // 2 days exactly
	}

	for _, test := range tests {
		t.Run(test.expected, func(t *testing.T) {
			result := formatDuration(test.duration)
			if result != test.expected {
				t.Errorf("formatDuration(%v) = %s, expected %s", test.duration, result, test.expected)
			}
		})
	}
}
