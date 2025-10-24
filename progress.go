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
	"strings"
	"sync"
	"time"

	"github.com/schollz/progressbar/v3"
)

// Statistics tracks copy operation statistics
type Statistics struct {
	mu                   sync.RWMutex
	TotalFiles           int
	TotalBytes           int64 // Total bytes to be processed
	Copied               int
	Skipped              int
	Failed               int
	BytesCopied          int64
	StartTime            time.Time
	EndTime              time.Time
	FailedFiles          []string
	LastBandwidthUpdate  time.Time
	BytesSinceLastUpdate int64
}

// NewStatistics creates a new statistics tracker
func NewStatistics(totalFiles int, totalBytes int64) *Statistics {
	now := time.Now()
	return &Statistics{
		TotalFiles:          totalFiles,
		TotalBytes:          totalBytes,
		StartTime:           now,
		LastBandwidthUpdate: now,
		FailedFiles:         make([]string, 0),
	}
}

// RecordCopy records a successful copy operation
func (s *Statistics) RecordCopy(bytesCopied int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.Copied++
	s.BytesCopied += bytesCopied
	s.BytesSinceLastUpdate += bytesCopied
}

// RecordSkip records a skipped file
func (s *Statistics) RecordSkip() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Skipped++
}

// RecordFailure records a failed operation
func (s *Statistics) RecordFailure(filename string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Failed++
	s.FailedFiles = append(s.FailedFiles, filename)
}

// Finish marks the end time
func (s *Statistics) Finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.EndTime = time.Now()
}

// GetCurrentBandwidth calculates current bandwidth in bytes per second
func (s *Statistics) GetCurrentBandwidth() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	timeDiff := now.Sub(s.LastBandwidthUpdate)

	// Update bandwidth every 2 seconds minimum
	if timeDiff < 2*time.Second {
		// Use overall average if we don't have recent data
		totalTime := now.Sub(s.StartTime)
		if totalTime > 0 {
			return float64(s.BytesCopied) / totalTime.Seconds()
		}
		return 0
	}

	// Calculate current bandwidth and reset counters
	var bandwidth float64
	if timeDiff > 0 && s.BytesSinceLastUpdate > 0 {
		bandwidth = float64(s.BytesSinceLastUpdate) / timeDiff.Seconds()
	}

	s.BytesSinceLastUpdate = 0
	s.LastBandwidthUpdate = now

	return bandwidth
}

// GetETA calculates estimated time to completion
func (s *Statistics) GetETA() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.TotalBytes == 0 || s.BytesCopied == 0 {
		return 0
	}

	elapsed := time.Since(s.StartTime)
	if elapsed <= 0 {
		return 0
	}

	// Calculate progress ratio
	progressRatio := float64(s.BytesCopied) / float64(s.TotalBytes)
	if progressRatio <= 0 {
		return 0
	}

	// Estimate total time and subtract elapsed time
	estimatedTotalTime := time.Duration(float64(elapsed) / progressRatio)
	eta := estimatedTotalTime - elapsed

	if eta < 0 {
		return 0
	}

	return eta
}

// GetSummary returns a summary of the statistics
func (s *Statistics) GetSummary() StatsSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	duration := s.EndTime.Sub(s.StartTime)
	if s.EndTime.IsZero() {
		duration = time.Since(s.StartTime)
	}

	return StatsSummary{
		TotalFiles:  s.TotalFiles,
		TotalBytes:  s.TotalBytes,
		Copied:      s.Copied,
		Skipped:     s.Skipped,
		Failed:      s.Failed,
		BytesCopied: s.BytesCopied,
		Duration:    duration,
		FailedFiles: append([]string(nil), s.FailedFiles...), // Copy slice
	}
}

// StatsSummary represents a snapshot of statistics
type StatsSummary struct {
	TotalFiles  int
	TotalBytes  int64
	Copied      int
	Skipped     int
	Failed      int
	BytesCopied int64
	Duration    time.Duration
	FailedFiles []string
}

// ProgressTracker manages progress bar and statistics
type ProgressTracker struct {
	bar     *progressbar.ProgressBar
	stats   *Statistics
	verbose bool
}

// NewProgressTracker creates a new progress tracker
func NewProgressTracker(totalFiles int, totalBytes int64, verbose bool) *ProgressTracker {
	// Create a custom progress bar with detailed information
	bar := progressbar.NewOptions(totalFiles,
		progressbar.OptionSetDescription("Copying files"),
		progressbar.OptionSetWidth(25), // Slightly smaller to make room for more info
		progressbar.OptionShowCount(),
		progressbar.OptionSetPredictTime(false), // We'll show our own ETA
		progressbar.OptionShowElapsedTimeOnFinish(),
		progressbar.OptionSetTheme(progressbar.Theme{
			Saucer:        "█",
			SaucerHead:    "█",
			SaucerPadding: " ",
			BarStart:      "|",
			BarEnd:        "|",
		}),
		// Custom render function to show our detailed stats
		progressbar.OptionOnCompletion(func() {
			fmt.Print("\n")
		}),
	)

	return &ProgressTracker{
		bar:     bar,
		stats:   NewStatistics(totalFiles, totalBytes),
		verbose: verbose,
	}
}

// Update updates the progress bar and statistics based on a copy result
func (pt *ProgressTracker) Update(result CopyResult) {
	if result.Success {
		if result.Skipped {
			pt.stats.RecordSkip()
		} else {
			pt.stats.RecordCopy(result.BytesCopied)
		}
	} else {
		pt.stats.RecordFailure(result.FileItem.RelativePath)
	}

	// Update the progress bar with custom description
	pt.updateProgressDescription()
	pt.bar.Add(1)
}

// updateProgressDescription updates the progress bar description with current stats
func (pt *ProgressTracker) updateProgressDescription() {
	pt.stats.mu.RLock()
	copied := pt.stats.Copied
	skipped := pt.stats.Skipped
	failed := pt.stats.Failed
	bytesCopied := pt.stats.BytesCopied
	totalBytes := pt.stats.TotalBytes
	pt.stats.mu.RUnlock()

	bandwidth := pt.stats.GetCurrentBandwidth()
	bandwidthStr := formatBandwidth(bandwidth)

	eta := pt.stats.GetETA()
	etaStr := formatDuration(eta)

	totalSizeStr := formatBytes(totalBytes)
	copiedSizeStr := formatBytes(bytesCopied)

	description := fmt.Sprintf("C:%d S:%d F:%d %s %s/%s ETA:%s",
		copied, skipped, failed, bandwidthStr, copiedSizeStr, totalSizeStr, etaStr)
	pt.bar.Describe(description)
}

// Finish completes the progress tracking
func (pt *ProgressTracker) Finish() {
	pt.bar.Finish()
	pt.stats.Finish()
}

// GetStatistics returns the current statistics
func (pt *ProgressTracker) GetStatistics() *Statistics {
	return pt.stats
}

// PrintSummary prints a summary report
func (pt *ProgressTracker) PrintSummary() {
	summary := pt.stats.GetSummary()

	fmt.Println("\n" + strings.Repeat("=", 60))
	fmt.Println("COPY OPERATION SUMMARY")
	fmt.Println(strings.Repeat("=", 60))

	fmt.Printf("Total files processed: %d\n", summary.TotalFiles)
	fmt.Printf("Files copied:          %d\n", summary.Copied)
	fmt.Printf("Files skipped:         %d\n", summary.Skipped)
	fmt.Printf("Files failed:          %d\n", summary.Failed)
	fmt.Printf("Total bytes copied:    %s\n", formatBytes(summary.BytesCopied))
	fmt.Printf("Duration:              %v\n", summary.Duration.Round(time.Millisecond))

	if summary.BytesCopied > 0 && summary.Duration > 0 {
		bytesPerSec := float64(summary.BytesCopied) / summary.Duration.Seconds()
		fmt.Printf("Average speed:         %s/s\n", formatBytes(int64(bytesPerSec)))
	}

	if len(summary.FailedFiles) > 0 {
		fmt.Println("\nFailed files:")
		for _, file := range summary.FailedFiles {
			fmt.Printf("  - %s\n", file)
		}
	}

	fmt.Println(strings.Repeat("=", 60))
}

// formatBytes formats bytes in human-readable format
func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// formatBandwidth formats bandwidth in human-readable format with /s suffix
func formatBandwidth(bytesPerSec float64) string {
	if bytesPerSec == 0 {
		return "0 B/s"
	}

	const unit = 1024
	if bytesPerSec < unit {
		return fmt.Sprintf("%.0f B/s", bytesPerSec)
	}

	div, exp := float64(unit), 0
	for n := bytesPerSec / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}

	// Use appropriate precision based on size
	var precision int
	if bytesPerSec/div >= 100 {
		precision = 0
	} else if bytesPerSec/div >= 10 {
		precision = 1
	} else {
		precision = 2
	}

	return fmt.Sprintf("%.*f %ciB/s", precision, bytesPerSec/div, "KMGTPE"[exp])
}

// formatDuration formats a duration in human-readable format
func formatDuration(d time.Duration) string {
	if d <= 0 {
		return "--"
	}

	// Round to seconds
	seconds := int(d.Seconds())

	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}

	minutes := seconds / 60
	seconds = seconds % 60

	if minutes < 60 {
		return fmt.Sprintf("%dm%ds", minutes, seconds)
	}

	hours := minutes / 60
	minutes = minutes % 60

	if hours < 24 {
		return fmt.Sprintf("%dh%dm", hours, minutes)
	}

	days := hours / 24
	hours = hours % 24

	return fmt.Sprintf("%dd%dh", days, hours)
}
