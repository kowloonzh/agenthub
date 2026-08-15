package herdr

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
)

// ErrMessageTooLarge is returned when a single JSON Lines message exceeds the
// configured limit.
var ErrMessageTooLarge = errors.New("herdr: message exceeds size limit")

// conn wraps a single Unix socket connection with a bounded JSON Lines reader
// and a serialized writer.
type conn struct {
	nc         net.Conn
	scanner    *bufio.Scanner
	maxMessage int
	writeMu    sync.Mutex
}

func dialConn(socketPath string, maxMessage int) (*conn, error) {
	nc, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("herdr: dial %s: %w", socketPath, err)
	}
	scanner := bufio.NewScanner(nc)
	scanner.Buffer(make([]byte, 0, 64*1024), maxMessage)
	return &conn{nc: nc, scanner: scanner, maxMessage: maxMessage}, nil
}

// write marshals v and writes it as a single JSON Lines record.
func (c *conn) write(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.writeRaw(line)
}

// writeRaw writes a pre-encoded line (already length-checked) plus newline.
func (c *conn) writeRaw(line []byte) error {
	if len(line) > c.maxMessage {
		return ErrMessageTooLarge
	}
	buf := make([]byte, 0, len(line)+1)
	buf = append(buf, line...)
	buf = append(buf, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.nc.Write(buf)
	return err
}

// read returns the next line. It reports ErrMessageTooLarge for oversized
// lines and io.EOF at end of stream.
func (c *conn) read() ([]byte, error) {
	if !c.scanner.Scan() {
		if err := c.scanner.Err(); err != nil {
			if errors.Is(err, bufio.ErrTooLong) {
				return nil, ErrMessageTooLarge
			}
			return nil, err
		}
		return nil, errors.New("herdr: connection closed")
	}
	// Copy: Scanner reuses its buffer.
	out := make([]byte, len(c.scanner.Bytes()))
	copy(out, c.scanner.Bytes())
	return out, nil
}

func (c *conn) close() error { return c.nc.Close() }
