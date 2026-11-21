package ingest

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"secop-radar/internal/socrata"
)

const rawExt = ".ndjson.gz"

// writeRawPage stores rows, already transformed, as dir/<offset>.ndjson.gz.
// It writes a temporary file and renames it, so a crash never leaves a
// truncated page that a later --from-raw would load as if it were complete.
func writeRawPage(dir string, offset int, rows []map[string]any) (err error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create raw dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "page-*.tmp")
	if err != nil {
		return fmt.Errorf("create raw page: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close() // may be closed already; the write error is what matters
			err = errors.Join(err, os.Remove(tmp.Name()))
		}
	}()
	buf := bufio.NewWriter(tmp)
	gz := gzip.NewWriter(buf)
	enc := json.NewEncoder(gz)
	for _, row := range rows {
		if err := enc.Encode(row); err != nil {
			return fmt.Errorf("encode raw row: %w", err)
		}
	}
	if err := errors.Join(gz.Close(), buf.Flush()); err != nil {
		return fmt.Errorf("write raw page: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close raw page: %w", err)
	}
	final := filepath.Join(dir, strconv.Itoa(offset)+rawExt)
	if err := os.Rename(tmp.Name(), final); err != nil {
		return fmt.Errorf("publish raw page %s: %w", final, err)
	}
	return nil
}

// rawPages yields every *.ndjson.gz file of dir as one page, in offset order.
// Page.Offset counts the rows yielded before it, which equals the API offset
// for files written by writeRawPage and stays meaningful for any other name.
func rawPages(dir string) iter.Seq2[socrata.Page, error] {
	return func(yield func(socrata.Page, error) bool) {
		files, err := filepath.Glob(filepath.Join(dir, "*"+rawExt))
		if err != nil {
			yield(socrata.Page{}, fmt.Errorf("list raw files in %s: %w", dir, err))
			return
		}
		if len(files) == 0 {
			yield(socrata.Page{}, fmt.Errorf("no %s files in %s", rawExt, dir))
			return
		}
		// Shorter names first puts "50000" before "100000": numeric order for
		// offsets, and a stable order for any other name.
		slices.SortFunc(files, func(a, b string) int {
			return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
		})
		offset := 0
		for _, f := range files {
			rows, err := readRawFile(f)
			if err != nil {
				yield(socrata.Page{Offset: offset}, err)
				return
			}
			if !yield(socrata.Page{Offset: offset, Rows: rows}, nil) {
				return
			}
			offset += len(rows)
		}
	}
}

func readRawFile(name string) (rows []map[string]any, err error) {
	f, err := os.Open(filepath.Clean(name))
	if err != nil {
		return nil, fmt.Errorf("open raw page: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return nil, fmt.Errorf("read raw page %s: %w", name, err)
	}
	dec := json.NewDecoder(gz)
	// Same decoding as the API client, so a page loaded from disk maps
	// exactly like the page that produced it.
	dec.UseNumber()
	for {
		var row map[string]any
		if err := dec.Decode(&row); errors.Is(err, io.EOF) {
			return rows, nil
		} else if err != nil {
			return nil, fmt.Errorf("read raw page %s: %w", name, err)
		}
		rows = append(rows, row)
	}
}
