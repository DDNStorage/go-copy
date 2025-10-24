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
	"log"
	"os"
	"time"
)

// Logger provides structured logging for the application
type Logger struct {
	verbose bool
	logger  *log.Logger
}

// NewLogger creates a new logger instance
func NewLogger(verbose bool) *Logger {
	return &Logger{
		verbose: verbose,
		logger:  log.New(os.Stderr, "", log.LstdFlags),
	}
}

// Info logs an informational message
func (l *Logger) Info(format string, args ...interface{}) {
	if l.verbose {
		l.logger.Printf("[INFO] "+format, args...)
	}
}

// Error logs an error message
func (l *Logger) Error(format string, args ...interface{}) {
	l.logger.Printf("[ERROR] "+format, args...)
}

// Debug logs a debug message (only in verbose mode)
func (l *Logger) Debug(format string, args ...interface{}) {
	if l.verbose {
		l.logger.Printf("[DEBUG] "+format, args...)
	}
}

// Fatal logs a fatal error and exits
func (l *Logger) Fatal(format string, args ...interface{}) {
	l.logger.Printf("[FATAL] "+format, args...)
	os.Exit(1)
}

// ErrorHandler provides centralized error handling
type ErrorHandler struct {
	logger *Logger
}

// NewErrorHandler creates a new error handler
func NewErrorHandler(logger *Logger) *ErrorHandler {
	return &ErrorHandler{
		logger: logger,
	}
}

// Handle handles an error with context
func (eh *ErrorHandler) Handle(err error, context string) error {
	if err != nil {
		eh.logger.Error("%s: %v", context, err)
		return fmt.Errorf("%s: %w", context, err)
	}
	return nil
}

// HandleFatal handles a fatal error
func (eh *ErrorHandler) HandleFatal(err error, context string) {
	if err != nil {
		eh.logger.Fatal("%s: %v", context, err)
	}
}

// Retry performs an operation with retry logic
func Retry(operation func() error, maxRetries int, delay time.Duration, logger *Logger) error {
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			logger.Debug("Retrying operation (attempt %d/%d)", attempt+1, maxRetries+1)
			time.Sleep(delay)
		}

		err := operation()
		if err == nil {
			return nil
		}

		lastErr = err
		logger.Debug("Operation failed (attempt %d/%d): %v", attempt+1, maxRetries+1, err)
	}

	return fmt.Errorf("operation failed after %d attempts: %w", maxRetries+1, lastErr)
}
