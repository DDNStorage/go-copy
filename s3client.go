package main

import (
	"context"
	"crypto/tls"
	"net/http"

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
func NewS3ClientManager(srcConfig, tgtConfig *RcloneConfig) (*S3ClientManager, error) {
	srcClient, err := createS3Client(srcConfig)
	if err != nil {
		return nil, err
	}

	var tgtClient *s3.Client
	if srcConfig == tgtConfig {
		// Same configuration, reuse client
		tgtClient = srcClient
	} else {
		tgtClient, err = createS3Client(tgtConfig)
		if err != nil {
			return nil, err
		}
	}

	return &S3ClientManager{
		SourceClient: srcClient,
		TargetClient: tgtClient,
	}, nil
}

// createS3Client creates an S3 client from rclone configuration
func createS3Client(rcloneConfig *RcloneConfig) (*s3.Client, error) {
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
		},
	}

	// Set custom endpoint if specified
	if rcloneConfig.Endpoint != "" {
		options = append(options, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(rcloneConfig.Endpoint)
		})
	}

	// Handle no_check_certificate option
	if rcloneConfig.NoCheckCertificate {
		// Create custom HTTP client with insecure TLS
		httpClient := &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: true,
				},
			},
		}

		options = append(options, func(o *s3.Options) {
			o.HTTPClient = httpClient
		})
	}

	return s3.NewFromConfig(cfg, options...), nil
}
