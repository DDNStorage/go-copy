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
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"os"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/logging"
)

// S3ClientManager manages S3 clients for source and target
type S3ClientManager struct {
	SourceClient *s3.Client
	TargetClient *s3.Client
}

// NewS3ClientManager creates S3 clients from rclone configurations
func NewS3ClientManager(srcConfig, tgtConfig *RcloneConfig, httpTraceFile string) (*S3ClientManager, error) {
	srcClient, err := createS3Client(srcConfig, httpTraceFile)
	if err != nil {
		return nil, err
	}

	// Always create separate clients to avoid HTTP request corruption
	// when performing concurrent operations, even with the same configuration
	tgtClient, err := createS3Client(tgtConfig, httpTraceFile)
	if err != nil {
		return nil, err
	}

	return &S3ClientManager{
		SourceClient: srcClient,
		TargetClient: tgtClient,
	}, nil
}

// createS3Client creates an S3 client from rclone configuration
func createS3Client(rcloneConfig *RcloneConfig, httpTraceFile string) (*s3.Client, error) {
	// Create AWS config with static credentials and disable logging
	cfg, err := config.LoadDefaultConfig(context.TODO(),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			rcloneConfig.AccessKeyID,
			rcloneConfig.SecretAccessKey,
			"",
		)),
		config.WithRegion(rcloneConfig.Region),
		config.WithLogger(logging.Nop{}), // Disable AWS SDK logging
	)
	if err != nil {
		return nil, err
	}

	// Create S3 client options
	options := []func(*s3.Options){
		func(o *s3.Options) {
			o.UsePathStyle = true // Use path-style addressing for compatibility
			o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		},
	}

	// Set custom endpoint if specified
	if rcloneConfig.Endpoint != "" {
		options = append(options, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(rcloneConfig.Endpoint)
		})
	}

	// Always create a custom HTTP client to ensure HTTP/1.1 and disable pipelining
	transport := &http.Transport{
		// Force HTTP/1.1 to avoid HTTP/2 multiplexing issues
		ForceAttemptHTTP2: false,
		// Disable HTTP/1.1 pipelining to avoid request corruption
		DisableKeepAlives:   false, // Keep connections alive but don't pipeline
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
	}

	// Handle no_check_certificate option
	if rcloneConfig.NoCheckCertificate {
		transport.TLSClientConfig = &tls.Config{
			InsecureSkipVerify: true,
		}
	}

	// Wrap transport with HTTP tracing if requested
	var finalTransport http.RoundTripper = transport
	if httpTraceFile != "" {
		finalTransport = &HTTPTraceTransport{
			Transport: transport,
			TraceFile: httpTraceFile,
		}
	}

	httpClient := &http.Client{
		Transport: finalTransport,
	}

	options = append(options, func(o *s3.Options) {
		o.HTTPClient = httpClient
	})

	return s3.NewFromConfig(cfg, options...), nil
}

// HTTPTraceTransport wraps an http.RoundTripper to log HTTP requests and responses
type HTTPTraceTransport struct {
	Transport   http.RoundTripper
	TraceFile   string
	mu          sync.Mutex
	logFile     *os.File
	connCounter int64
	connMap     map[string]int64 // maps "localAddr->remoteAddr" to connection ID
}

// RoundTrip implements the http.RoundTripper interface
func (t *HTTPTraceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Ensure log file is open
	if err := t.ensureLogFile(); err != nil {
		// If we can't open the log file, just proceed without logging
		return t.Transport.RoundTrip(req)
	}

	var connID int64
	var connKey string

	// Create a trace to capture connection information
	trace := &httptrace.ClientTrace{
		GotConn: func(connInfo httptrace.GotConnInfo) {
			if connInfo.Conn != nil {
				localAddr := connInfo.Conn.LocalAddr().String()
				remoteAddr := connInfo.Conn.RemoteAddr().String()
				connKey = fmt.Sprintf("%s->%s", localAddr, remoteAddr)
				connID = t.getOrCreateConnectionID(connKey, connInfo.Reused)
			}
		},
	}

	// Add the trace to the request context
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))

	// Log request (we'll update connID after the trace fires)
	t.logRequest(req, 0) // Use 0 initially, we'll log the connection info separately

	// Execute the request
	resp, err := t.Transport.RoundTrip(req)

	// Log response with actual connection ID
	if resp != nil {
		t.logResponse(resp, connID, connKey)
	}

	return resp, err
}

// ensureLogFile opens the log file if it's not already open
func (t *HTTPTraceTransport) ensureLogFile() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.logFile != nil {
		return nil
	}

	// Initialize connection map if needed
	if t.connMap == nil {
		t.connMap = make(map[string]int64)
	}

	file, err := os.OpenFile(t.TraceFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}

	t.logFile = file
	return nil
}

// getOrCreateConnectionID returns a connection ID for the actual TCP connection
func (t *HTTPTraceTransport) getOrCreateConnectionID(connKey string, reused bool) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()

	// Check if we've seen this connection before
	if connID, exists := t.connMap[connKey]; exists {
		return connID
	}

	// New connection, assign a new ID
	t.connCounter++
	t.connMap[connKey] = t.connCounter
	return t.connCounter
}

// logRequest logs the HTTP request headers
func (t *HTTPTraceTransport) logRequest(req *http.Request, connID int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.logFile == nil {
		return
	}

	timestamp := time.Now().Format("2006-01-02 15:04:05.000")
	if connID > 0 {
		fmt.Fprintf(t.logFile, "\n=== REQUEST %s [conn-%d] ===\n", timestamp, connID)
	} else {
		fmt.Fprintf(t.logFile, "\n=== REQUEST %s [conn-pending] ===\n", timestamp)
	}
	fmt.Fprintf(t.logFile, "%s %s %s\n", req.Method, req.URL.String(), req.Proto)

	// Log headers
	for name, values := range req.Header {
		for _, value := range values {
			fmt.Fprintf(t.logFile, "%s: %s\n", name, value)
		}
	}

	// Log body length if available
	if req.ContentLength > 0 {
		fmt.Fprintf(t.logFile, "Content-Length: %d\n", req.ContentLength)
	}

	fmt.Fprintf(t.logFile, "\n")
}

// logResponse logs the HTTP response headers
func (t *HTTPTraceTransport) logResponse(resp *http.Response, connID int64, connKey string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.logFile == nil {
		return
	}

	timestamp := time.Now().Format("2006-01-02 15:04:05.000")
	if connID > 0 {
		fmt.Fprintf(t.logFile, "=== RESPONSE %s [conn-%d] %s ===\n", timestamp, connID, connKey)
	} else {
		fmt.Fprintf(t.logFile, "=== RESPONSE %s [conn-unknown] ===\n", timestamp)
	}
	fmt.Fprintf(t.logFile, "%s %s\n", resp.Proto, resp.Status)

	// Log headers
	for name, values := range resp.Header {
		for _, value := range values {
			fmt.Fprintf(t.logFile, "%s: %s\n", name, value)
		}
	}

	fmt.Fprintf(t.logFile, "\n")
}

// Close closes the log file
func (t *HTTPTraceTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.logFile != nil {
		err := t.logFile.Close()
		t.logFile = nil
		return err
	}
	return nil
}
