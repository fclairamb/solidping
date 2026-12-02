package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

var errBoom = errors.New("boom")

func TestStatusRecorder(t *testing.T) {
	t.Parallel()

	rec := NewStatusRecorder(httptest.NewRecorder())
	if got := rec.Status(nil); got != http.StatusOK {
		t.Fatalf("default status = %d", got)
	}

	if got := rec.Status(errBoom); got != http.StatusInternalServerError {
		t.Fatalf("error without header = %d", got)
	}

	rec.WriteHeader(http.StatusTeapot)

	if got := rec.Status(errBoom); got != http.StatusTeapot {
		t.Fatalf("error with header = %d", got)
	}

	if _, err := rec.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}

	if rec.Bytes() != 5 {
		t.Fatalf("bytes = %d", rec.Bytes())
	}
}
