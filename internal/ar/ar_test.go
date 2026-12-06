package ar

import (
	"bytes"
	"testing"
)

func TestArchiveRoundTrip(t *testing.T) {
	in := []Member{
		{Name: "foo.o", Data: []byte("GOCOBJ01odd")},
		{Name: "bar.o", Data: []byte("GOCOBJ01even")},
	}
	raw, err := Create(in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte("!<arch>\n")) {
		t.Fatalf("missing ar magic")
	}
	out, err := Read(raw)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(out) != len(in) {
		t.Fatalf("got %d members, want %d", len(out), len(in))
	}
	for i := range in {
		if out[i].Name != in[i].Name || !bytes.Equal(out[i].Data, in[i].Data) {
			t.Fatalf("member %d mismatch: got (%q, %q) want (%q, %q)", i, out[i].Name, out[i].Data, in[i].Name, in[i].Data)
		}
	}
}
