package dwarf

import (
	"debug/dwarf"
	"testing"
)

func TestBuildParsesBack(t *testing.T) {
	info := Info{
		Producer: "test",
		Name:     "a.c",
		CompDir:  "/tmp",
		Files:    []string{"a.c"},
		Lines: []LineEntry{
			{Addr: 0x1000, File: 1, Line: 3},
			{Addr: 0x1010, File: 1, Line: 4},
		},
		Funcs:   []Func{{Name: "f", Addr: 0x1000, End: 0x1010, DeclFile: 1, DeclLine: 3}},
		TextLow: 0x1000,
		TextEnd: 0x1020,
	}
	secs := Build(info)
	for _, name := range []string{".debug_abbrev", ".debug_info", ".debug_line"} {
		if len(secs[name]) == 0 {
			t.Fatalf("section %s is empty", name)
		}
	}

	d, err := dwarf.New(secs[".debug_abbrev"], nil, nil, secs[".debug_info"], secs[".debug_line"], nil, nil, nil)
	if err != nil {
		t.Fatalf("parse DWARF: %v", err)
	}
	r := d.Reader()
	e, err := r.Next()
	if err != nil || e == nil {
		t.Fatalf("compile unit: entry=%v err=%v", e, err)
	}
	if e.Tag != dwarf.TagCompileUnit {
		t.Fatalf("first DIE tag = %v, want compile unit", e.Tag)
	}
	if name, _ := e.Val(dwarf.AttrName).(string); name != "a.c" {
		t.Errorf("CU name = %q, want a.c", name)
	}

	lr, err := d.LineReader(e)
	if err != nil || lr == nil {
		t.Fatalf("line reader: %v", err)
	}
	var le dwarf.LineEntry
	if err := lr.Next(&le); err != nil {
		t.Fatalf("first line: %v", err)
	}
	if le.Address != 0x1000 || le.Line != 3 {
		t.Errorf("first line = {addr:%#x line:%d}, want {0x1000 3}", le.Address, le.Line)
	}

	e, err = r.Next()
	if err != nil || e == nil {
		t.Fatalf("subprogram: entry=%v err=%v", e, err)
	}
	if e.Tag != dwarf.TagSubprogram {
		t.Fatalf("second DIE tag = %v, want subprogram", e.Tag)
	}
	if name, _ := e.Val(dwarf.AttrName).(string); name != "f" {
		t.Errorf("subprogram name = %q, want f", name)
	}
	if line, _ := e.Val(dwarf.AttrDeclLine).(int64); line != 3 {
		t.Errorf("decl line = %d, want 3", line)
	}
}
