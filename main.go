// main.go
// A Go command-line tool for backing up and restoring directories.
// It takes a target directory path and an optional restore flag.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// A BackupInfo struct to hold the path and timestamp of a backup directory.
type BackupInfo struct {
	path      string
	timestamp time.Time
}

// copyDir recursively copies a directory from a source path to a destination path,
// skipping any hidden files or directories (those starting with a dot).
func copyDir(src, dst string) error {
	// Walk the source directory to find all files and subdirectories.
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// Get the relative path from the source directory.
		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		// Check if the file or directory is hidden.
		// We use d.Name() to check the base name of the entry.
		if strings.HasPrefix(d.Name(), ".") && path != src {
			if d.IsDir() {
				// If it's a hidden directory, skip it and all its contents.
				fmt.Printf("Skipping hidden directory: '%s'\n", path)
				return filepath.SkipDir
			}
			// If it's a hidden file, skip it and continue the walk.
			fmt.Printf("Skipping hidden file: '%s'\n", path)
			return nil
		}

		// Construct the destination path.
		destPath := filepath.Join(dst, relPath)

		// Check for read permission on the source entry.
		if d.Type().IsRegular() {
			if _, err := os.Stat(path); err != nil {
				return fmt.Errorf("read permission denied for file '%s': %w", path, err)
			}
		}

		// If it's a directory, create it in the destination.
		if d.IsDir() {
			// Check for write permission on the parent of the new directory.
			parentOfNewDir := filepath.Dir(destPath)
			if _, err := os.Stat(parentOfNewDir); os.IsPermission(err) {
				return fmt.Errorf("write permission denied for parent directory '%s': %w", parentOfNewDir, err)
			}
			return os.MkdirAll(destPath, d.Type().Perm())
		}

		// If it's a file, copy its content.
		srcFile, err := os.Open(path)
		if err != nil {
			return err
		}
		defer srcFile.Close()

		dstFile, err := os.Create(destPath)
		if err != nil {
			return err
		}
		defer dstFile.Close()

		_, err = io.Copy(dstFile, srcFile)
		return err
	})
}

// backup performs the backup operation.
func backup(targetPath string) {
	// Get the parent directory of the target.
	parentDir := filepath.Dir(targetPath)
	targetName := filepath.Base(targetPath)

	// Create a timestamp for the new directory name.
	timestamp := time.Now().Format("2006-01-02_15-04-05")
	backupDirName := fmt.Sprintf("%s_%s", targetName, timestamp)
	backupPath := filepath.Join(parentDir, backupDirName)

	fmt.Printf("Starting backup of '%s' to '%s'... %s\n", targetPath, backupPath, targetName)

	// return
	// Check if we have permission to write to the parent directory.
	if _, err := os.Stat(parentDir); err != nil {
		fmt.Fprintf(os.Stderr, "Error checking parent directory '%s': %v\n", parentDir, err)
		return
	}

	// Create the new backup directory.
	if err := os.MkdirAll(backupPath, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating backup directory: %v\n", err)
		return
	}

	// Copy the contents of the target directory to the new backup directory.
	if err := copyDir(targetPath, backupPath); err != nil {
		fmt.Fprintf(os.Stderr, "Error during backup: %v\n", err)
		return
	}

	fmt.Printf("Backup successful! The backup is located at '%s'\n", backupPath)
}

// restore performs the restore operation.
func restore(targetPath string) {
	parentDir := filepath.Dir(targetPath)
	targetName := filepath.Base(targetPath)

	// Find all potential backup directories.
	entries, err := os.ReadDir(parentDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading parent directory: %v\n", err)
		return
	}

	var backups []BackupInfo
	prefix := fmt.Sprintf("%s_", targetName)

	// Filter for directories that match the backup naming convention and parse their timestamps.
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
			timestampStr := strings.TrimPrefix(entry.Name(), prefix)
			timestamp, err := time.Parse("2006-01-02_15-04-05", timestampStr)
			if err == nil {
				backups = append(backups, BackupInfo{
					path:      filepath.Join(parentDir, entry.Name()),
					timestamp: timestamp,
				})
			}
		}
	}

	// If no backups are found, exit.
	if len(backups) == 0 {
		fmt.Println("No backups found for this target directory.")
		return
	}

	// Sort the backups to find the most recent one.
	sort.Slice(backups, func(i, j int) bool {
		return backups[i].timestamp.After(backups[j].timestamp)
	})

	latestBackup := backups[0]
	fmt.Printf("Found latest backup: '%s'\n", latestBackup.path)

	fmt.Printf("Starting restore from '%s' to '%s'...\n", latestBackup.path, targetPath)

	// Check if we have write permission on the target's parent directory.
	if _, err := os.Stat(parentDir); err != nil {
		fmt.Fprintf(os.Stderr, "Error checking parent directory '%s' for write permission: %v\n", parentDir, err)
		return
	}

	// Remove the existing target directory to ensure a clean restore.
	if err := os.RemoveAll(targetPath); err != nil {
		fmt.Fprintf(os.Stderr, "Error removing old target directory: %v\n", err)
		return
	}
	// Recreate the target directory.
	if err := os.MkdirAll(targetPath, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creating target directory for restore: %v\n", err)
		return
	}

	// Copy the contents of the latest backup to the target directory.
	if err := copyDir(latestBackup.path, targetPath); err != nil {
		fmt.Fprintf(os.Stderr, "Error during restore: %v\n", err)
		return
	}

	fmt.Printf("Restore successful!\n")
}

func main() {
	// Define command-line flags.
	target := flag.String("target", "", "The target directory to backup or restore.")
	restoreFlag := flag.Bool("restore", false, "Use this flag to restore from the latest backup instead of creating a new one.")
	flag.Parse()

	// Check if the target argument is provided.
	if *target == "" {
		fmt.Println("Please provide a target directory using the -target flag.")
		flag.Usage()
		os.Exit(1)
	}

	// Check if the target directory exists and we can access it.
	if _, err := os.Stat(*target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "Error: The target directory '%s' does not exist.\n", *target)
		} else if errors.Is(err, os.ErrPermission) {
			fmt.Fprintf(os.Stderr, "Error: Permission denied to access the target directory '%s'. Please check your permissions.\n", *target)
		} else {
			fmt.Fprintf(os.Stderr, "Error checking target directory '%s': %v\n", *target, err)
		}
		os.Exit(1)
	}

	// Perform either backup or restore based on the flag.
	if *restoreFlag {
		restore(*target)
	} else {
		backup(*target)
	}
}
