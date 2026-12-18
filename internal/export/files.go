package export

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Publish only after a complete write. Link provides exclusive creation
// even when another process races us to the destination.
func WriteFile(path string, force bool, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".fount-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	b := bufio.NewWriter(f)
	err = write(b)
	if err == nil {
		err = b.Flush()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if force {
		return os.Rename(f.Name(), path)
	}
	if err = os.Link(f.Name(), path); errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists (use -force to replace): %w", path, err)
	}
	return err
}

func WriteJSON(path string, replace bool, v any) error {
	return WriteFile(path, replace, func(w io.Writer) error { return json.NewEncoder(w).Encode(v) })
}

func WriteData(path string, data []byte) error {
	return WriteFile(path, false, func(w io.Writer) error { _, err := w.Write(data); return err })
}
