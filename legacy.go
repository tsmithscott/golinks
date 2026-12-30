package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The original golinks kept its links in a Bitcask v1 database: a directory of
// append-only *.data files. Each record is
//
//	key length (4) | value length (8) | key | value | CRC-32 of value (4) | expiry (8)
//
// in big-endian order. A later record replaces an earlier one with the same
// key, and an empty value deletes it.
const (
	legacyKeyPrefix = "bookmark_"
	legacyMaxKey    = 1 << 16
	legacyMaxValue  = 1 << 24
)

func hasLegacyData(dir string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*.data"))
	return len(files) > 0
}

// readLegacy returns the links in a database written by the original golinks.
// It only reads, so the original can still be run against the same directory.
func readLegacy(dir string) (map[string]string, error) {
	var meta struct {
		Version int `json:"db_version"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("config.json: %w", err)
	}
	if meta.Version != 1 {
		return nil, fmt.Errorf("unsupported database version %d, expected 1", meta.Version)
	}

	files, err := filepath.Glob(filepath.Join(dir, "*.data"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files) // names are zero-padded, so this is also write order

	stored := map[string]string{}
	var order []string // keys by most recent write, oldest first
	for i, file := range files {
		err := readLegacyFile(file, func(key, value string) {
			stored[key] = value
			order = append(order, key)
		})
		if errors.Is(err, io.ErrUnexpectedEOF) && i == len(files)-1 {
			// A crash can leave half a record at the very end.
			log.Printf("import: ignoring an incomplete final record in %s", file)
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}

	// The original looked links up in lowercase but saved them as typed, so
	// "add Foo" could never be used. Lowercase those, unless that would replace
	// a link that did work.
	links := map[string]string{}
	for _, key := range order {
		name, ok := strings.CutPrefix(key, legacyKeyPrefix)
		value := stored[key]
		if !ok || name == "" || value == "" {
			continue
		}
		lower := strings.ToLower(name)
		if lower != name && stored[legacyKeyPrefix+lower] != "" {
			log.Printf("import: skipping %q (%s) because %q also exists", name, value, lower)
			continue
		}
		links[lower] = value
	}
	return links, nil
}

func readLegacyFile(path string, record func(key, value string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	r := bufio.NewReader(f)
	var header [12]byte
	for {
		if _, err := io.ReadFull(r, header[:]); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		keyLen := binary.BigEndian.Uint32(header[:4])
		valueLen := binary.BigEndian.Uint64(header[4:])
		if keyLen == 0 || keyLen > legacyMaxKey || valueLen > legacyMaxValue {
			return errors.New("corrupt record header")
		}
		body := make([]byte, uint64(keyLen)+valueLen+12)
		if _, err := io.ReadFull(r, body); err == io.EOF {
			return io.ErrUnexpectedEOF
		} else if err != nil {
			return err
		}
		key := string(body[:keyLen])
		value := body[keyLen : uint64(keyLen)+valueLen]
		if sum := binary.BigEndian.Uint32(body[len(body)-12:]); sum != crc32.ChecksumIEEE(value) {
			return fmt.Errorf("checksum mismatch for %q", key)
		}
		record(key, string(value))
	}
}
