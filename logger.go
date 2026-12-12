
package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	maxLogSize      int64 = 15 * 1024 * 1024 // 15 MB
	logSyncInterval       = 2 * time.Second
	logCheckEvery         = 64
)

var (
	loggerMu sync.Mutex

	logger      *log.Logger
	logFile     *os.File
	logFilePath = "bot.log"

	logWriteCount int
	lastLogSync   time.Time
)

// InitLogger initializes console + file logging.
func InitLogger() {
	loggerMu.Lock()
	defer loggerMu.Unlock()

	// Close previous file safely if initialized again.
	if logFile != nil {
		_ = logFile.Sync()
		_ = logFile.Close()
		logFile = nil
	}

	logger = log.New(
		os.Stdout,
		"",
		log.LstdFlags|log.Lmicroseconds,
	)

	absPath, err := filepath.Abs(logFilePath)
	if err == nil {
		logFilePath = absPath
	}

	if err := openLogFileLocked(); err != nil {
		logger.Printf("[ERROR] Cannot open log file %s: %v", logFilePath, err)
		logger.SetOutput(os.Stdout)
		return
	}

	logger.SetOutput(io.MultiWriter(os.Stdout, logFile))

	lastLogSync = time.Now()
	logWriteCount = 0

	logger.Println("[INFO] Logger initialized")
}

// Log writes to console and bot.log.
// Safe for concurrent goroutines.
func Log(format string, args ...any) {
	loggerMu.Lock()
	defer loggerMu.Unlock()

	if logger == nil {
		logger = log.New(
			os.Stdout,
			"",
			log.LstdFlags|log.Lmicroseconds,
		)
	}

	// Always print to console.
	logger.Printf(format, args...)

	if logFile == nil {
		return
	}

	logWriteCount++

	now := time.Now()

	// Periodically sync file data.
	if now.Sub(lastLogSync) >= logSyncInterval {
		if err := logFile.Sync(); err != nil {
			logger.Printf("[WARN] Log sync failed: %v", err)
		}
		lastLogSync = now
	}

	// Check file size after a batch of writes.
	if logWriteCount >= logCheckEvery {
		logWriteCount = 0
		rotateLogIfNeededLocked()
	}
}

// openLogFileLocked must be called with loggerMu locked.
func openLogFileLocked() error {
	file, err := os.OpenFile(
		logFilePath,
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		0600,
	)
	if err != nil {
		return err
	}

	logFile = file
	return nil
}

// rotateLogIfNeededLocked must be called with loggerMu locked.
func rotateLogIfNeededLocked() {
	if logFile == nil {
		return
	}

	info, err := logFile.Stat()
	if err != nil {
		logger.Printf("[WARN] Cannot stat log file: %v", err)
		return
	}

	if info.Size() < maxLogSize {
		return
	}

	// Sync and close old file.
	if err := logFile.Sync(); err != nil {
		logger.Printf("[WARN] Sync before rotation failed: %v", err)
	}

	if err := logFile.Close(); err != nil {
		logger.Printf("[WARN] Close before rotation failed: %v", err)
	}

	logFile = nil

	oldPath := filepath.Join(
		filepath.Dir(logFilePath),
		"bot.old.log",
	)

	_ = os.Remove(oldPath)

	if err := os.Rename(logFilePath, oldPath); err != nil {
		logger.Printf("[ERROR] Log rotation rename failed: %v", err)

		// Try reopening original file.
		if reopenErr := openLogFileLocked(); reopenErr != nil {
			logger.Printf("[ERROR] Cannot reopen log file: %v", reopenErr)
			logger.SetOutput(os.Stdout)
			return
		}

		logger.SetOutput(io.MultiWriter(os.Stdout, logFile))
		return
	}

	// Create a new bot.log.
	if err := openLogFileLocked(); err != nil {
		logger.Printf("[ERROR] Cannot create new log file: %v", err)
		logger.SetOutput(os.Stdout)
		return
	}

	logger.SetOutput(io.MultiWriter(os.Stdout, logFile))

	lastLogSync = time.Now()
	logWriteCount = 0

	logger.Println("[INFO] Log rotation completed")
}

// CloseLogger flushes and closes the log file.
// Call during graceful shutdown.
func CloseLogger() {
	loggerMu.Lock()
	defer loggerMu.Unlock()

	if logFile == nil {
		return
	}

	if err := logFile.Sync(); err != nil && logger != nil {
		logger.Printf("[WARN] Final log sync failed: %v", err)
	}

	if err := logFile.Close(); err != nil && logger != nil {
		logger.Printf("[WARN] Log file close failed: %v", err)
	}

	logFile = nil

	if logger != nil {
		logger.SetOutput(os.Stdout)
	}
}



// package main

// import (
// 	"fmt"
// 	"log"
// 	"os"
// 	"path/filepath"
// 	"sync"
// 	"time"
// )

// const (
// 	maxLogSize       = 15 * 1024 * 1024 // 15 MB
// 	logSizeCheckGap  = 5 * time.Second
// 	logSyncGap       = 2 * time.Second
// 	logSizeCheckStep = 64
// )

// var (
// 	logger      *log.Logger
// 	logFile     *os.File
// 	logFilePath string
// 	logMu       sync.Mutex

// 	lastLogSync  time.Time
// 	lastSizeCheck time.Time
// 	logWriteCount int
// )

// func InitLogger() {
// 	logMu.Lock()
// 	defer logMu.Unlock()

// 	absPath, err := filepath.Abs("bot.log")
// 	if err == nil {
// 		logFilePath = absPath
// 	} else {
// 		logFilePath = "bot.log"
// 	}

// 	if logFile != nil {
// 		_ = logFile.Sync()
// 		_ = logFile.Close()
// 		logFile = nil
// 	}

// 	f, err := os.OpenFile(
// 		logFilePath,
// 		os.O_APPEND|os.O_CREATE|os.O_WRONLY,
// 		0644,
// 	)

// 	if err != nil {
// 		logger = log.New(os.Stdout, "", 0)

// 		fmt.Printf("[%s] Logger file open failed: %v -> console only\n",
// 			time.Now().Format("15:04:05.000"), err)
// 		return
// 	}

// 	logFile = f
// 	logger = log.New(f, "", 0)

// 	now := time.Now()
// 	lastLogSync = now
// 	lastSizeCheck = now
// 	logWriteCount = 0

// 	initLine := fmt.Sprintf(
// 		"[%s] Logger initialized -> %s",
// 		now.Format("15:04:05.000"),
// 		logFilePath,
// 	)

// 	fmt.Println(initLine)
// 	_, _ = fmt.Fprintln(logFile, initLine)
// 	_ = logFile.Sync()
// }

// // Log is safe for concurrent goroutines.
// // Existing Log(format, args...) calls remain compatible.
// func Log(format string, a ...interface{}) {
// 	msg := fmt.Sprintf(format, a...)

// 	line := fmt.Sprintf(
// 		"[%s] %s",
// 		time.Now().Format("15:04:05.000"),
// 		msg,
// 	)

// 	logMu.Lock()
// 	defer logMu.Unlock()

// 	// Always show logs in the console.
// 	fmt.Println(line)

// 	// Console-only fallback.
// 	if logFile == nil {
// 		if logger == nil {
// 			logger = log.New(os.Stdout, "", 0)
// 		}
// 		return
// 	}

// 	// Write to file without syncing the disk on every message.
// 	if logger == nil {
// 		logger = log.New(logFile, "", 0)
// 	}

// 	logger.Println(line)
// 	logWriteCount++

// 	now := time.Now()

// 	// Sync periodically instead of after every log.
// 	if now.Sub(lastLogSync) >= logSyncGap {
// 		if err := logFile.Sync(); err != nil {
// 			fmt.Printf("[%s] Log sync failed: %v\n",
// 				now.Format("15:04:05.000"), err)
// 		}
// 		lastLogSync = now
// 	}

// 	// Check file size periodically, not on every message.
// 	if logWriteCount >= logSizeCheckStep ||
// 		now.Sub(lastSizeCheck) >= logSizeCheckGap {

// 		logWriteCount = 0
// 		lastSizeCheck = now

// 		rotateLogLocked()
// 	}
// }

// // rotateLogLocked must only be called while logMu is locked.
// func rotateLogLocked() {
// 	if logFile == nil {
// 		return
// 	}

// 	info, err := logFile.Stat()
// 	if err != nil {
// 		fmt.Printf("[%s] Log stat failed: %v\n",
// 			time.Now().Format("15:04:05.000"), err)
// 		return
// 	}

// 	if info.Size() < maxLogSize {
// 		return
// 	}

// 	now := time.Now()

// 	// Flush pending writes before rotation.
// 	_ = logFile.Sync()
// 	_ = logFile.Close()
// 	logFile = nil
// 	logger = nil

// 	oldPath := filepath.Join(
// 		filepath.Dir(logFilePath),
// 		"bot.old.log",
// 	)

// 	_ = os.Remove(oldPath)

// 	if err := os.Rename(logFilePath, oldPath); err != nil {
// 		fmt.Printf("[%s] Log rotation rename failed: %v\n",
// 			now.Format("15:04:05.000"), err)

// 		reopenLogLocked()
// 		return
// 	}

// 	reopenLogLocked()

// 	if logFile != nil {
// 		rotationLine := fmt.Sprintf(
// 			"[%s] Log rotated -> %s",
// 			now.Format("15:04:05.000"),
// 			oldPath,
// 		)

// 		fmt.Println(rotationLine)
// 		logger.Println(rotationLine)
// 		_ = logFile.Sync()

// 		lastLogSync = now
// 		lastSizeCheck = now
// 	}
// }

// // reopenLogLocked must only be called while logMu is locked.
// func reopenLogLocked() {
// 	f, err := os.OpenFile(
// 		logFilePath,
// 		os.O_APPEND|os.O_CREATE|os.O_WRONLY,
// 		0644,
// 	)

// 	if err != nil {
// 		logFile = nil
// 		logger = log.New(os.Stdout, "", 0)

// 		fmt.Printf("[%s] Log reopen failed: %v -> console only\n",
// 			time.Now().Format("15:04:05.000"), err)
// 		return
// 	}

// 	logFile = f
// 	logger = log.New(f, "", 0)
// }
