// Package ar reads and writes standard Unix static library archives ("!<arch>\n")
// storing relocatable gocc object files (.o).
package ar

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

const magic = "!<arch>\n"

// Member is a single object file stored inside a Unix .a archive.
type Member struct {
	Name string
	Data []byte
}

// Create encodes members into a standard Unix ar archive ("!<arch>\n").
func Create(members []Member) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(magic)
	for _, m := range members {
		name := m.Name
		if name == "" {
			name = "member.o"
		}
		if len(name) > 15 {
			name = name[:15]
		}
		nameField := name + "/"
		hdr := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n",
			nameField, 0, 0, 0, 0644, len(m.Data))
		if len(hdr) != 60 {
			return nil, fmt.Errorf("ar: internal header size %d != 60 for %q", len(hdr), m.Name)
		}
		buf.WriteString(hdr)
		buf.Write(m.Data)
		if len(m.Data)%2 == 1 {
			buf.WriteByte('\n')
		}
	}
	return buf.Bytes(), nil
}

// Read decodes a standard Unix ar archive into its constituent members.
// Special GNU/BSD symbol table ("/", "//") entries are skipped automatically.
func Read(data []byte) ([]Member, error) {
	if len(data) < len(magic) || string(data[:len(magic)]) != magic {
		return nil, fmt.Errorf("ar: invalid archive magic")
	}
	pos := len(magic)
	var longNames []byte
	var out []Member
	for pos < len(data) {
		if pos+60 > len(data) {
			return nil, fmt.Errorf("ar: truncated member header at offset %d", pos)
		}
		hdr := data[pos : pos+60]
		if hdr[58] != '`' || hdr[59] != '\n' {
			return nil, fmt.Errorf("ar: bad header trailer at offset %d", pos)
		}
		rawName := strings.TrimRight(string(hdr[0:16]), " ")
		sizeStr := strings.TrimSpace(string(hdr[48:58]))
		size, err := strconv.Atoi(sizeStr)
		if err != nil || size < 0 {
			return nil, fmt.Errorf("ar: invalid member size %q at offset %d", sizeStr, pos)
		}
		pos += 60
		if pos+size > len(data) {
			return nil, fmt.Errorf("ar: truncated member %q body", rawName)
		}
		body := append([]byte(nil), data[pos:pos+size]...)
		pos += size
		if size%2 == 1 && pos < len(data) && data[pos] == '\n' {
			pos++
		}

		// Skip symbol table / string table special members.
		if rawName == "/" || rawName == "/SYM64/" {
			continue
		}
		if rawName == "//" {
			longNames = body
			continue
		}
		name := strings.TrimSuffix(rawName, "/")
		if strings.HasPrefix(rawName, "/") && len(longNames) > 0 {
			if off, err := strconv.Atoi(rawName[1:]); err == nil && off >= 0 && off < len(longNames) {
				end := bytes.IndexByte(longNames[off:], '\n')
				if end < 0 {
					end = len(longNames) - off
				}
				name = strings.TrimSuffix(string(longNames[off:off+end]), "/")
			}
		}
		out = append(out, Member{Name: name, Data: body})
	}
	return out, nil
}
