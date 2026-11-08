package cotahist

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// ErrNoTrailer is returned when the input ends without a 99 record.
var ErrNoTrailer = errors.New("cotahist: file ended without trailer record")

// Reader streams quotes from a COTAHIST file without holding it in memory.
//
//	r := cotahist.NewReader(f)
//	hdr, err := r.Header()
//	for {
//	    q, err := r.Next()
//	    if errors.Is(err, io.EOF) { break }
//	    ...
//	}
//	tr := r.Trailer() // non-nil once Next returned io.EOF
type Reader struct {
	sc      *bufio.Scanner
	line    int
	header  *Header
	trailer *Trailer
	done    bool
	err     error
}

// NewReader wraps r. The input must start with the 00 record.
func NewReader(r io.Reader) *Reader {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	return &Reader{sc: sc}
}

// nextRecord returns the next non-empty record, CR stripped, validated to
// RecordLen bytes. ok=false at clean EOF.
func (r *Reader) nextRecord() (rec []byte, ok bool, err error) {
	for r.sc.Scan() {
		r.line++
		b := bytes.TrimRight(r.sc.Bytes(), "\r")
		if len(b) == 0 {
			continue // tolerate a stray blank line (e.g. final newline)
		}
		if len(b) != RecordLen {
			// Seen in the wild (COTAHIST_A2026, one line): a name with an
			// accented character encoded as UTF-8 inside an otherwise
			// Latin-1 file, making the record 246 bytes. If the line is
			// valid UTF-8 and is exactly RecordLen characters long, fold it
			// back to Latin-1 so the fixed-width columns line up again.
			fixed, ok := utf8ToLatin1(b)
			if !ok {
				return nil, false, fmt.Errorf("cotahist: line %d: record has %d bytes, want %d", r.line, len(b), RecordLen)
			}
			b = fixed
		}
		return b, true, nil
	}
	if err := r.sc.Err(); err != nil {
		return nil, false, fmt.Errorf("cotahist: line %d: %w", r.line, err)
	}
	return nil, false, nil
}

// Header reads and returns the 00 record. Safe to call more than once.
func (r *Reader) Header() (*Header, error) {
	if r.header != nil {
		return r.header, nil
	}
	if r.err != nil {
		return nil, r.err
	}
	rec, ok, err := r.nextRecord()
	if err != nil {
		return nil, r.fail(err)
	}
	if !ok {
		return nil, r.fail(errors.New("cotahist: empty file"))
	}
	if t := recordType(rec); t != TypeHeader {
		return nil, r.fail(fmt.Errorf("cotahist: line %d: expected header record %q, got %q", r.line, TypeHeader, t))
	}
	h, err := parseHeader(rec, r.line)
	if err != nil {
		return nil, r.fail(err)
	}
	r.header = h
	return h, nil
}

// Next returns the next quote. It returns io.EOF after the trailer has been
// read and validated; any other error is fatal for this reader.
func (r *Reader) Next() (*Quote, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.done {
		return nil, io.EOF
	}
	if r.header == nil {
		if _, err := r.Header(); err != nil {
			return nil, err
		}
	}
	rec, ok, err := r.nextRecord()
	if err != nil {
		return nil, r.fail(err)
	}
	if !ok {
		return nil, r.fail(ErrNoTrailer)
	}
	switch t := recordType(rec); t {
	case TypeQuote:
		q, err := parseQuote(rec, r.line)
		if err != nil {
			return nil, r.fail(err)
		}
		return q, nil
	case TypeTrailer:
		tr, err := parseTrailer(rec, r.line)
		if err != nil {
			return nil, r.fail(err)
		}
		if err := r.finish(tr); err != nil {
			return nil, r.fail(err)
		}
		return nil, io.EOF
	case TypeHeader:
		return nil, r.fail(fmt.Errorf("cotahist: line %d: unexpected second header record", r.line))
	default:
		return nil, r.fail(fmt.Errorf("cotahist: line %d: unknown record type %q", r.line, t))
	}
}

// finish validates the trailer against what was read and checks nothing
// follows it.
func (r *Reader) finish(tr *Trailer) error {
	if tr.ArchiveName != r.header.ArchiveName {
		return fmt.Errorf("cotahist: trailer archive name %q differs from header %q", tr.ArchiveName, r.header.ArchiveName)
	}
	// B3 is not consistent about what TOTREG counts. Observed on real files:
	//   - daily 2026 and annual 2021–2024: every line, header and trailer
	//     included (14990 quotes -> 14992);
	//   - annual 2025 and 2026: quote records only (3174698 quotes -> 3174698).
	// Accept either; reject anything else.
	lines := int64(r.line)
	if tr.TotalRecords != lines && tr.TotalRecords != lines-2 {
		return fmt.Errorf("cotahist: trailer declares %d records but %d lines (%d quotes) were read", tr.TotalRecords, lines, lines-2)
	}
	if rec, ok, err := r.nextRecord(); err != nil {
		return err
	} else if ok {
		return fmt.Errorf("cotahist: line %d: unexpected record %q after trailer", r.line, recordType(rec))
	}
	r.trailer = tr
	r.done = true
	return nil
}

// Trailer returns the validated 99 record, or nil if Next has not yet
// returned io.EOF.
func (r *Reader) Trailer() *Trailer { return r.trailer }

// Line is the number of lines consumed so far.
func (r *Reader) Line() int { return r.line }

func (r *Reader) fail(err error) error {
	r.err = err
	return err
}

// utf8ToLatin1 re-encodes a UTF-8 record as Latin-1 when, and only when, it
// decodes to exactly RecordLen characters. Code points outside Latin-1 are
// replaced by '?' so column positions are preserved.
func utf8ToLatin1(b []byte) ([]byte, bool) {
	if len(b) <= RecordLen || !utf8.Valid(b) || utf8.RuneCount(b) != RecordLen {
		return nil, false
	}
	out := make([]byte, 0, RecordLen)
	for _, r := range string(b) {
		if r > 0xFF {
			r = '?'
		}
		out = append(out, byte(r))
	}
	return out, true
}
