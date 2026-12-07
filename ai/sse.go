package ai

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// maxEventBytes caps one server-sent event. A provider's largest event is
// one chunk of a streamed answer, a few kilobytes; anything near this size
// is a broken or hostile stream.
const maxEventBytes = 8 << 20

// sseEvent is one dispatched server-sent event.
type sseEvent struct {
	Event string // the "event:" field, "" when the stream names none
	Data  string // the "data:" lines, joined by "\n"
}

// Done reports the "[DONE]" sentinel OpenAI-style streams end with.
func (e sseEvent) Done() bool { return e.Data == "[DONE]" }

// sseReader reads a text/event-stream body: "event:" and "data:" fields,
// dispatched at each blank line. Comment lines (":") and the "id:" and
// "retry:" fields are ignored.
type sseReader struct {
	r *bufio.Reader
}

func newSSEReader(r io.Reader) *sseReader {
	return &sseReader{r: bufio.NewReaderSize(r, 64<<10)}
}

var errEventTooLarge = errors.New("a streamed event was larger than 8 MB")

// Next returns the next event. At the end of the body it dispatches a last
// event that was not followed by a blank line, then answers io.EOF. Any
// other error is the body's read error.
func (s *sseReader) Next() (sseEvent, error) {
	var ev sseEvent
	var data []byte
	hasData := false
	for {
		line, err := s.readLine()
		if err != nil {
			if err == io.EOF && hasData {
				ev.Data = string(data)
				return ev, nil
			}
			return sseEvent{}, err
		}
		if len(line) == 0 {
			if hasData {
				ev.Data = string(data)
				return ev, nil
			}
			ev = sseEvent{}
			continue
		}
		if line[0] == ':' {
			continue
		}
		field, value := line, []byte(nil)
		if i := bytes.IndexByte(line, ':'); i >= 0 {
			field, value = line[:i], line[i+1:]
			if len(value) > 0 && value[0] == ' ' {
				value = value[1:]
			}
		}
		switch string(field) {
		case "event":
			ev.Event = string(value)
		case "data":
			if hasData {
				data = append(data, '\n')
			}
			data = append(data, value...)
			hasData = true
			if len(data) > maxEventBytes {
				return sseEvent{}, errEventTooLarge
			}
		}
	}
}

// readLine returns one line without its line ending ("\n", "\r\n").
func (s *sseReader) readLine() ([]byte, error) {
	var line []byte
	for {
		chunk, err := s.r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxEventBytes {
			return nil, errEventTooLarge
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			if err == io.EOF && len(line) > 0 {
				return bytes.TrimRight(line, "\r\n"), nil
			}
			return nil, err
		}
		return bytes.TrimRight(line, "\r\n"), nil
	}
}
