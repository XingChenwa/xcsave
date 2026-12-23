// Package wasimodule adapts an existing form/editor HTTP handler to a WASI
// command. Serve handles one JSON request; ServeStream retains a handler using
// length-prefixed frames. The host mounts a selected copy at /workspace and
// persistent module data at /data. Logs must go to stderr.
package wasimodule

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
)

func Serve(handler http.Handler) error { return ServeIO(os.Stdin, os.Stdout, handler) }

// ServeStream retains the handler in one WASI session. Each request and response
// is prefixed by its byte length as a little-endian uint32. No socket is opened.
func ServeStream(handler http.Handler) error { return ServeStreamIO(os.Stdin, os.Stdout, handler) }

func ServeStreamIO(in io.Reader, out io.Writer, handler http.Handler) error {
	for {
		var header [4]byte
		if _, err := io.ReadFull(in, header[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		size := binary.LittleEndian.Uint32(header[:])
		if size == 0 || size > (1<<20)+4096 {
			return fmt.Errorf("invalid portable frame size")
		}
		input := make([]byte, size)
		if _, err := io.ReadFull(in, input); err != nil {
			return err
		}
		var response bytes.Buffer
		if err := ServeIO(bytes.NewReader(input), &response, handler); err != nil {
			return err
		}
		if response.Len() > 5<<20 {
			return fmt.Errorf("portable response frame exceeds limit")
		}
		binary.LittleEndian.PutUint32(header[:], uint32(response.Len()))
		if _, err := out.Write(header[:]); err != nil {
			return err
		}
		if _, err := out.Write(response.Bytes()); err != nil {
			return err
		}
	}
}

func ServeIO(in io.Reader, out io.Writer, handler http.Handler) error {
	var envelope struct {
		Method string          `json:"method"`
		Path   string          `json:"path"`
		Query  string          `json:"query"`
		Body   json.RawMessage `json:"body"`
	}
	d := json.NewDecoder(io.LimitReader(in, (1<<20)+4096))
	if err := d.Decode(&envelope); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF || (envelope.Method != "GET" && envelope.Method != "POST") || (envelope.Path != "/xcsave/form" && envelope.Path != "/xcsave/editor" && !bytes.HasPrefix([]byte(envelope.Path), []byte("/xcsave/editor/"))) {
		return fmt.Errorf("invalid portable request")
	}
	target := "http://module.invalid" + envelope.Path
	if envelope.Query != "" {
		target += "?" + envelope.Query
	}
	req := httptest.NewRequest(envelope.Method, target, bytes.NewReader(envelope.Body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-XCSAVE-Editor-Protocol", "2")
	if token := os.Getenv("XCSAVE_MODULE_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Body.Len() > 4<<20 || !json.Valid(recorder.Body.Bytes()) {
		return fmt.Errorf("portable handler must return JSON within 4 MiB")
	}
	return json.NewEncoder(out).Encode(struct {
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
	}{recorder.Code, recorder.Body.Bytes()})
}
