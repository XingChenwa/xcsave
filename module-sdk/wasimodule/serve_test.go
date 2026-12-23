package wasimodule

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestHTTPHandlerAdapterPreservesRequestAndResponse(t *testing.T) {
	input := bytes.NewBufferString(`{"method":"POST","path":"/xcsave/editor/save","query":"offset=20&limit=10","body":{"note":"hello"}}`)
	var output bytes.Buffer
	err := ServeIO(input, &output, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Query().Get("offset") != "20" || r.Header.Get("X-XCSAVE-Editor-Protocol") != "2" {
			t.Error("request not preserved")
		}
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["note"] != "hello" {
			t.Error(body)
		}
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(map[string]bool{"saved": true})
	}))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Status int
		Body   map[string]bool
	}
	if err = json.Unmarshal(output.Bytes(), &result); err != nil || result.Status != 201 || !result.Body["saved"] {
		t.Fatal(output.String(), err)
	}
}

func TestStreamAdapterRetainsHandlerAndRejectsOversize(t *testing.T) {
	var input, output bytes.Buffer
	request := []byte(`{"method":"GET","path":"/xcsave/editor"}`)
	for range 3 {
		binary.Write(&input, binary.LittleEndian, uint32(len(request)))
		input.Write(request)
	}
	count := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		json.NewEncoder(w).Encode(map[string]int{"counter": count})
	})
	if err := ServeStreamIO(&input, &output, handler); err != nil {
		t.Fatal(err)
	}
	for expected := 1; expected <= 3; expected++ {
		var size uint32
		if err := binary.Read(&output, binary.LittleEndian, &size); err != nil {
			t.Fatal(err)
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(&output, body); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			Status int
			Body   struct{ Counter int }
		}
		if err := json.Unmarshal(body, &reply); err != nil || reply.Status != 200 || reply.Body.Counter != expected {
			t.Fatal(string(body), err)
		}
	}
	if output.Len() != 0 {
		t.Fatal("unexpected trailing frame")
	}
	input.Reset()
	binary.Write(&input, binary.LittleEndian, uint32((1<<20)+4097))
	if err := ServeStreamIO(&input, &output, handler); err == nil {
		t.Fatal("oversize frame accepted")
	}
}
