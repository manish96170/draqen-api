package localfs

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const (
	magic      = "DQLF1"
	trailerMax = 16 << 10
	fixedTail  = 4 + len(magic)
)

// meta is the trailer of an object file: body, then JSON, then its length (4 bytes, big endian), then the magic.
type meta struct {
	Key    string `json:"k"`
	CT     string `json:"c,omitempty"`
	Size   int64  `json:"s"`
	ETag   string `json:"e"`
	Mod    int64  `json:"m"`
	Retain int64  `json:"r,omitempty"`
}

func (m meta) locked(now time.Time) bool { return m.Retain > now.UnixNano() }

func (m meta) info(b objectstore.Bucket) objectstore.Info {
	in := objectstore.Info{Bucket: b, Key: m.Key, Size: m.Size, ContentType: m.CT, ETag: m.ETag, ModTime: time.Unix(0, m.Mod).UTC()}
	if m.Retain != 0 {
		in.RetainUntil = time.Unix(0, m.Retain).UTC()
	}
	return in
}

func writeTrailer(w io.Writer, m meta) error {
	j, err := json.Marshal(m)
	if err != nil || len(j) > trailerMax {
		return corrupt("Put")
	}
	out := binary.BigEndian.AppendUint32(append([]byte(nil), j...), uint32(len(j))) //nolint:gosec // G115: len(j) <= trailerMax, checked above
	_, err = w.Write(append(out, magic...))
	return err
}

func corrupt(op string) error { return perr(ports.KindIntegrity, op, "stored object is damaged") }

// readMeta parses the trailer of f and checks that it describes exactly the bytes in front of it.
func readMeta(op string, f *os.File) (meta, error) {
	st, err := f.Stat()
	if err != nil || st.Size() < int64(fixedTail) {
		return meta{}, corrupt(op)
	}
	var tail [fixedTail]byte
	if _, err := f.ReadAt(tail[:], st.Size()-int64(fixedTail)); err != nil || string(tail[4:]) != magic {
		return meta{}, corrupt(op)
	}
	n := int64(binary.BigEndian.Uint32(tail[:4]))
	if n == 0 || n > trailerMax || n+int64(fixedTail) > st.Size() {
		return meta{}, corrupt(op)
	}
	j := make([]byte, n)
	if _, err := f.ReadAt(j, st.Size()-int64(fixedTail)-n); err != nil {
		return meta{}, corrupt(op)
	}
	var m meta
	if json.Unmarshal(j, &m) != nil || m.Size != st.Size()-int64(fixedTail)-n {
		return meta{}, corrupt(op)
	}
	return m, nil
}
