package client

import (
	"bytes"
	"testing"

	"github.com/bazelbuild/remote-apis-sdks/go/pkg/outerr"
)

func TestTeeOutErr_WriteOut(t *testing.T) {
	rec := outerr.NewRecordingOutErr()
	var buf bytes.Buffer
	tee := &teeOutErr{rec: rec, stream: &buf}

	tee.WriteOut([]byte("hello stdout"))

	if got := string(rec.Stdout()); got != "hello stdout" {
		t.Errorf("RecordingOutErr stdout = %q, want %q", got, "hello stdout")
	}
	if got := buf.String(); got != "hello stdout" {
		t.Errorf("stream buffer = %q, want %q", got, "hello stdout")
	}
}

func TestTeeOutErr_WriteErr(t *testing.T) {
	rec := outerr.NewRecordingOutErr()
	var buf bytes.Buffer
	tee := &teeOutErr{rec: rec, stream: &buf}

	tee.WriteErr([]byte("hello stderr"))

	if got := string(rec.Stderr()); got != "hello stderr" {
		t.Errorf("RecordingOutErr stderr = %q, want %q", got, "hello stderr")
	}
	if got := buf.String(); got != "hello stderr" {
		t.Errorf("stream buffer = %q, want %q", got, "hello stderr")
	}
}

func TestTeeOutErr_MultipleCalls(t *testing.T) {
	rec := outerr.NewRecordingOutErr()
	var buf bytes.Buffer
	tee := &teeOutErr{rec: rec, stream: &buf}

	tee.WriteOut([]byte("out1 "))
	tee.WriteErr([]byte("err1 "))
	tee.WriteOut([]byte("out2"))
	tee.WriteErr([]byte("err2"))

	if got, want := string(rec.Stdout()), "out1 out2"; got != want {
		t.Errorf("RecordingOutErr stdout = %q, want %q", got, want)
	}
	if got, want := string(rec.Stderr()), "err1 err2"; got != want {
		t.Errorf("RecordingOutErr stderr = %q, want %q", got, want)
	}
	if got, want := buf.String(), "out1 err1 out2err2"; got != want {
		t.Errorf("stream buffer = %q, want %q", got, want)
	}
}
