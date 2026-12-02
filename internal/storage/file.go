package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// The file path is expanded against the snap environment when read or written.
const (
	filePathEnvVar  = "INFERENCE_STORAGE_FILE"
	defaultFilePath = "$SNAP_DATA/storage.json"
)

type file interface {
	read() (*Document, error)
	// readLocked returns the document and a function releasing the lock held until it is called.
	readLocked() (*Document, func(), error)
	write(doc *Document) error
}

type diskFile struct {
	path string
}

func newDiskFile(path string) *diskFile {
	return &diskFile{path: path}
}

func filePath() string {
	customFilePath := os.Getenv(filePathEnvVar)
	if customFilePath != "" {
		return os.ExpandEnv(customFilePath)
	}
	return os.ExpandEnv(defaultFilePath)
}

func (f *diskFile) read() (*Document, error) {
	path := os.ExpandEnv(f.path)

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		doc := newDocument()
		return &doc, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading storage %s: %w", path, err)
	}
	var doc Document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing storage %s: %w", path, err)
	}
	return &doc, nil
}

func (f *diskFile) write(doc *Document) error {
	path := os.ExpandEnv(f.path)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding storage: %w", err)
	}
	data = append(data, '\n')
	if err := replaceFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing storage %s: %w", path, err)
	}
	return nil
}

func (f *diskFile) lock() (func(), error) {
	path := os.ExpandEnv(f.path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	lockFile, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX); err != nil {
		_ = lockFile.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	}, nil
}

func (f *diskFile) readLocked() (*Document, func(), error) {
	unlock, err := f.lock()
	if err != nil {
		return nil, nil, fmt.Errorf("locking storage: %w", err)
	}
	doc, err := f.read()
	if err != nil {
		unlock()
		return nil, nil, fmt.Errorf("reading storage: %w", err)
	}
	return doc, unlock, nil
}

func replaceFile(path string, data []byte, mode os.FileMode) (err error) {
	tempFile, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tempPath := tempFile.Name()
	defer func() {
		if removeErr := os.Remove(tempPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("removing temporary storage file: %w", removeErr))
		}
	}()

	if err := tempFile.Chmod(mode); err != nil {
		_ = tempFile.Close()
		return err
	}
	if _, err := tempFile.Write(data); err != nil {
		_ = tempFile.Close()
		return err
	}
	if err := tempFile.Sync(); err != nil {
		_ = tempFile.Close()
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}
