package workload

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/DoraTiger/fount-workloads/internal/config"
)

const CurrentFormat = "fount-next/v5"
const FormatV4 = "fount-next/v4"
const FormatV3 = "fount-next/v3"

var Version = "0.5.0"

type Document struct {
	Generator string    `json:"generator"`
	Hash      string    `json:"sha256"`
	Workload  *Workload `json:"workload"`
}

func Generate(c config.Config) (Document, error) {
	w, err := generate(c)
	if err != nil {
		return Document{}, err
	}
	if _, err := w.CheckedStats(); err != nil {
		return Document{}, err
	}
	sum, err := Digest(w)
	return Document{Generator: Version, Hash: sum, Workload: w}, err
}

func Digest(w any) (string, error) {
	h := sha256.New()
	if err := json.NewEncoder(h).Encode(w); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func CheckedFormat(format string) bool {
	return format == FormatV3 || format == FormatV4 || format == CurrentFormat
}

func (d *Document) Load(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(d); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("unexpected data after workload")
	}
	w := d.Workload
	if w == nil || w.Format != "fount-next/v1" && w.Format != "fount-next/v2" && !CheckedFormat(w.Format) {
		return errors.New("unsupported workload format")
	}
	hash, err := Digest(w)
	if !CheckedFormat(w.Format) {
		// New config and analysis fields would change older digests. Verify
		// the original compact object (with its historical field order).
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		var old struct{ Workload json.RawMessage }
		if err := json.NewDecoder(f).Decode(&old); err != nil {
			return err
		}
		var raw bytes.Buffer
		if err := json.Compact(&raw, old.Workload); err != nil {
			return err
		}
		raw.WriteByte('\n')
		hash = fmt.Sprintf("%x", sha256.Sum256(raw.Bytes()))
	}
	if err != nil {
		return err
	}
	if hash != d.Hash {
		return errors.New("workload checksum mismatch")
	}
	if err := w.Validate(); err != nil {
		return err
	}
	if w.Format != FormatV3 && CheckedFormat(w.Format) {
		_, err = w.CheckedStats()
	}
	return err
}
