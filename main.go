package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	filesFrom   string
	workerCount int
	verbose     bool
	verify      bool
	httpTrace   string
)

func main() {
	var rootCmd = &cobra.Command{
		Use:   "go-copy [source] [target]",
		Short: "A slimmed-down S3 copy utility similar to rclone",
		Long: `go-copy is a lightweight S3 copy utility that reads credentials from rclone.conf
and uses the same syntax for source and target (config:bucket).

Examples:
  go-copy --files-from files.txt myremote:mybucket/source/ myremote:mybucket/target/
  go-copy --worker-count 10 --files-from list.txt remote1:bucket1/ remote2:bucket2/
  go-copy --verify --files-from files.txt myremote:source/ myremote:target/`,
		Args: cobra.ExactArgs(2),
		RunE: runCopy,
	}

	rootCmd.Flags().StringVar(&filesFrom, "files-from", "", "Read list of files to copy from specified file")
	rootCmd.Flags().IntVar(&workerCount, "worker-count", 4, "Number of concurrent copy workers")
	rootCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Enable verbose output")
	rootCmd.Flags().BoolVar(&verify, "verify", false, "Verify copied files by downloading and comparing SHA1 hashes")
	rootCmd.Flags().StringVar(&httpTrace, "http-trace", "", "Log HTTP request/response headers to specified file")

	// Mark files-from as required
	rootCmd.MarkFlagRequired("files-from")

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runCopy(cmd *cobra.Command, args []string) error {
	source := args[0]
	target := args[1]

	if verbose {
		fmt.Printf("Source: %s\n", source)
		fmt.Printf("Target: %s\n", target)
		fmt.Printf("Files from: %s\n", filesFrom)
		fmt.Printf("Worker count: %d\n", workerCount)
		fmt.Printf("Verify: %t\n", verify)
	}

	// Parse source and target specifications
	srcRemote, srcBucket, srcPath, err := ParseRemoteSpec(source)
	if err != nil {
		return fmt.Errorf("invalid source specification: %w", err)
	}

	tgtRemote, tgtBucket, tgtPath, err := ParseRemoteSpec(target)
	if err != nil {
		return fmt.Errorf("invalid target specification: %w", err)
	}

	if verbose {
		fmt.Printf("Source: remote=%s, bucket=%s, path=%s\n", srcRemote, srcBucket, srcPath)
		fmt.Printf("Target: remote=%s, bucket=%s, path=%s\n", tgtRemote, tgtBucket, tgtPath)
	}

	// Load configurations
	srcConfig, err := LoadRcloneConfig(srcRemote)
	if err != nil {
		return fmt.Errorf("failed to load source config: %w", err)
	}

	var tgtConfig *RcloneConfig
	if tgtRemote == srcRemote {
		tgtConfig = srcConfig
	} else {
		tgtConfig, err = LoadRcloneConfig(tgtRemote)
		if err != nil {
			return fmt.Errorf("failed to load target config: %w", err)
		}
	}

	// Create copy manager and run the copy operation
	copyManager := NewCopyManager(CopyManagerConfig{
		SourceConfig: srcConfig,
		TargetConfig: tgtConfig,
		SourceBucket: srcBucket,
		TargetBucket: tgtBucket,
		SourcePath:   srcPath,
		TargetPath:   tgtPath,
		WorkerCount:  workerCount,
		Verbose:      verbose,
		Verify:       verify,
		HTTPTrace:    httpTrace,
	})

	return copyManager.Run(filesFrom)
}
