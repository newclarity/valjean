package wpsrc

import (
	"bytes"
	"encoding/hex"
	"io"
	"strings"
)

// sqlValue is one value of an INSERT tuple.
type sqlValue struct {
	Text string
	Null bool
}

// sqlTable holds a table's column names and the rows its INSERTs carried.
type sqlTable struct {
	Name    string
	Columns []string
	Rows    [][]sqlValue
}

// Row returns the row as a column name → text map.
func (t *sqlTable) Row(i int) (row map[string]string) {
	row = make(map[string]string, len(t.Columns))
	for j, v := range t.Rows[i] {
		if j >= len(t.Columns) {
			break
		}
		row[t.Columns[j]] = v.Text
	}
	return row
}

// sqlDump is the parsed part of a mysqldump or phpMyAdmin export.
type sqlDump struct {
	// tables holds the tables wanted by name.
	tables map[string]*sqlTable
	// created lists every table the dump creates or inserts into, in order.
	created []string
}

// sqlDumpParser reads the statements of a dump without a MySQL server. It
// understands CREATE TABLE (for column names) and INSERT/REPLACE statements
// with or without a column list, single- or double-quoted strings with
// backslash escapes or doubled quotes, NULL, numbers, 0x hex literals and
// charset introducers such as _binary.
//
// It reads the dump in chunks: data is a window onto the file that fill
// slides forward, so memory holds one chunk, not the whole file.
type sqlDumpParser struct {
	r     io.Reader
	data  []byte
	pos   int
	chunk int
	eof   bool
	err   error
	want  func(table string) bool
	keep  func(t *sqlTable, row []sqlValue) bool
	dump  *sqlDump
}

// sqlDumpArgs configures parseSQLDumpFrom.
type sqlDumpArgs struct {
	Reader io.Reader
	// Chunk is how many bytes to read at a time.
	Chunk int
	// Want says which tables' rows to keep.
	Want func(table string) bool
	// Keep, when set, says which rows of a wanted table to keep.
	Keep func(t *sqlTable, row []sqlValue) bool
}

// parseSQLDump parses data, keeping rows only for tables want accepts.
func parseSQLDump(data []byte, want func(table string) bool) (dump *sqlDump, err error) {
	return parseSQLDumpFrom(sqlDumpArgs{Reader: bytes.NewReader(data), Chunk: len(data) + 1, Want: want})
}

// DefaultReadBuffer is how much of a dump is read at a time unless told.
const DefaultReadBuffer = 256 << 20

// parseSQLDumpFrom parses a dump read from args.Reader.
func parseSQLDumpFrom(args sqlDumpArgs) (dump *sqlDump, err error) {
	if args.Chunk <= 0 {
		args.Chunk = DefaultReadBuffer
	}
	p := &sqlDumpParser{
		r:     args.Reader,
		chunk: args.Chunk,
		want:  args.Want,
		keep:  args.Keep,
		dump:  &sqlDump{tables: map[string]*sqlTable{}},
	}
	err = p.parse()
	if err == nil {
		err = p.err
	}
	if err != nil {
		goto end
	}
	dump = p.dump
end:
	return dump, err
}

// fill reads the next chunk, keeping the unread bytes, and reports whether
// it read anything.
func (p *sqlDumpParser) fill() (ok bool) {
	var n int
	var buf []byte

	if p.eof {
		goto end
	}
	// The unread bytes move to the front of the same buffer, which is only
	// replaced, at twice the size needed, when a long value outgrows it.
	buf = p.data[:0]
	if cap(buf)-(len(p.data)-p.pos) < p.chunk {
		buf = make([]byte, 0, 2*(len(p.data)-p.pos+p.chunk))
	}
	buf = append(buf, p.data[p.pos:]...)
	p.data, p.pos = buf, 0
	n, p.err = io.ReadFull(p.r, p.data[len(p.data):len(p.data)+p.chunk])
	p.data = p.data[:len(p.data)+n]
	if p.err == io.EOF || p.err == io.ErrUnexpectedEOF {
		p.err = nil
		p.eof = true
	}
	if p.err != nil {
		p.eof = true
	}
	ok = n > 0
end:
	return ok
}

// ensure makes n bytes past pos available when the file has them.
func (p *sqlDumpParser) ensure(n int) bool {
	for len(p.data)-p.pos < n && p.fill() {
	}
	return len(p.data)-p.pos >= n
}

// lineEnd is the offset from pos of the next newline, reading on until one
// is found, or of the end of the file.
func (p *sqlDumpParser) lineEnd() (end int) {
	var from int

	for {
		end = bytes.IndexByte(p.data[p.pos+from:], '\n')
		if end >= 0 {
			end += from
			break
		}
		from = len(p.data) - p.pos
		if !p.fill() {
			end = len(p.data) - p.pos
			break
		}
	}
	return end
}

// find is the offset from pos of word, ignoring case, within a statement
// header; -1 when it is not near.
func (p *sqlDumpParser) find(word string) (i int) {
	p.ensure(4096)
	i = indexFold(p.data[p.pos:], word)
	return i
}

func (p *sqlDumpParser) parse() (err error) {
	for p.ensure(1) {
		p.ensure(len("CREATE TABLE"))
		switch {
		case hasPrefixFold(p.data[p.pos:], "CREATE TABLE"):
			p.parseCreate()
		case hasPrefixFold(p.data[p.pos:], "INSERT"), hasPrefixFold(p.data[p.pos:], "REPLACE"):
			err = p.parseInsert()
			if err != nil {
				goto end
			}
		default:
			p.skipLine()
		}
	}
end:
	return err
}

// restOfLine returns the bytes from pos to the end of the line.
func (p *sqlDumpParser) restOfLine() []byte {
	var end int

	// lineEnd may slide the window, so pos is read after it.
	end = p.lineEnd()
	return p.data[p.pos : p.pos+end]
}

// skipLine moves past the next newline without holding the whole line.
func (p *sqlDumpParser) skipLine() {
	var end int

	for {
		end = bytes.IndexByte(p.data[p.pos:], '\n')
		if end >= 0 {
			p.pos += end + 1
			break
		}
		p.pos = len(p.data)
		if !p.fill() {
			break
		}
	}
}

// table returns the wanted table name, creating its entry, or nil.
func (p *sqlDumpParser) table(name string) (t *sqlTable) {
	t = p.dump.tables[name]
	if t != nil {
		goto end
	}
	if !containsString(p.dump.created, name) {
		p.dump.created = append(p.dump.created, name)
	}
	if !p.want(name) {
		goto end
	}
	t = &sqlTable{Name: name}
	p.dump.tables[name] = t
end:
	return t
}

// parseCreate reads a CREATE TABLE statement's column names. Column lines
// start with a quoted identifier; key and constraint lines do not.
func (p *sqlDumpParser) parseCreate() {
	var t *sqlTable
	var name string
	var line []byte
	var trimmed []byte

	line = bytes.TrimLeft(p.restOfLine()[len("CREATE TABLE"):], " \t")
	if hasPrefixFold(line, "IF NOT EXISTS") {
		line = line[len("IF NOT EXISTS"):]
	}
	name = identAfter(line, 0)
	t = p.table(name)
	if bytes.HasSuffix(bytes.TrimSpace(line), []byte(";")) {
		// The whole statement is on one line, as BackupBuddy writes it.
		if t != nil {
			t.Columns = inlineColumns(line)
		}
		p.skipLine()
		goto end
	}
	p.skipLine()
	for p.ensure(1) {
		line = p.restOfLine()
		trimmed = bytes.TrimSpace(line)
		if len(trimmed) > 0 && trimmed[0] == ')' {
			p.skipLine()
			break
		}
		if t != nil && len(trimmed) > 0 && (trimmed[0] == '`' || trimmed[0] == '"') {
			t.Columns = append(t.Columns, identAfter(trimmed, 0))
		}
		p.skipLine()
	}
end:
	return
}

// inlineColumns returns the column names of a CREATE TABLE statement written
// on one line: the definitions between its outer parentheses that start with
// a quoted identifier. Key and constraint definitions do not.
func inlineColumns(line []byte) (cols []string) {
	var open, depth, start int
	var quote byte
	var def []byte

	open = bytes.IndexByte(line, '(')
	if open < 0 {
		goto end
	}
	start = open + 1
	for i := start; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '`' || c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == ',' && depth == 0, c == ')':
			def = bytes.TrimSpace(line[start:i])
			if len(def) > 0 && (def[0] == '`' || def[0] == '"') {
				cols = append(cols, identAfter(def, 0))
			}
			start = i + 1
			if c == ')' {
				goto end
			}
		}
	}
end:
	return cols
}

// parseInsert reads one INSERT or REPLACE statement through its final ';'.
func (p *sqlDumpParser) parseInsert() (err error) {
	var t *sqlTable
	var name string
	var cols []string
	var into int
	var values int

	into = p.find("INTO")
	if into < 0 {
		p.skipLine()
		goto end
	}
	p.pos += into + len("INTO")
	name = identAfter(p.data[p.pos:], 0)
	t = p.table(name)
	values = p.find("VALUES")
	if values < 0 {
		err = NewErr(ErrParsingDump, "table", name, "reason", "INSERT without VALUES")
		goto end
	}
	cols = columnList(p.data[p.pos : p.pos+values])
	if t != nil && len(cols) > 0 {
		t.Columns = cols
	}
	p.pos += values + len("VALUES")
	err = p.parseTuples(t)
end:
	return err
}

// parseTuples reads "(...),(...);" storing rows in t when t is not nil.
// Values of tables not kept are scanned but never copied.
func (p *sqlDumpParser) parseTuples(t *sqlTable) (err error) {
	var row []sqlValue
	var field strings.Builder
	var token strings.Builder
	var inRow, inStr, quoted, keep bool
	var quote byte
	var c byte

	keep = t != nil
	for {
		if p.pos >= len(p.data) && !p.fill() {
			break
		}
		if inStr {
			// Most of a dump is string contents: copy up to the next quote
			// or backslash in one go.
			n := plainRun(p.data[p.pos:], quote)
			if keep {
				field.Write(p.data[p.pos : p.pos+n])
			}
			p.pos += n
			if p.pos >= len(p.data) {
				continue
			}
		}
		c = p.data[p.pos]
		p.pos++
		switch {
		case inStr && c == '\\' && p.ensure(1):
			if keep {
				field.WriteByte(unescape(p.data[p.pos]))
			}
			p.pos++
		case inStr && c == quote && p.ensure(1) && p.data[p.pos] == quote:
			if keep {
				field.WriteByte(quote)
			}
			p.pos++
		case inStr && c == quote:
			inStr = false
		case inStr:
			if keep {
				field.WriteByte(c)
			}
		case !inRow && c == ';':
			goto end
		case !inRow && c == '(':
			inRow = true
			row = nil
			field.Reset()
			token.Reset()
			quoted = false
		case !inRow:
			// Whitespace and commas between tuples.
		case c == '\'' || c == '"':
			inStr, quoted, quote = true, true, c
			// A charset introducer such as _binary before a string is dropped.
			token.Reset()
		case c == ',' || c == ')':
			if keep {
				row = append(row, finishValue(&field, &token, quoted))
			}
			token.Reset()
			quoted = false
			if c == ')' {
				inRow = false
				if keep && (p.keep == nil || p.keep(t, row)) {
					t.Rows = append(t.Rows, row)
				}
			}
		case c == ' ' || c == '\n' || c == '\r' || c == '\t':
			// Whitespace around values.
		default:
			if keep {
				token.WriteByte(c)
			}
		}
	}
	if inRow || inStr {
		err = NewErr(ErrParsingDump, "reason", "statement ends inside a row")
	}
end:
	return err
}

// plainRun is how many bytes of b come before the next quote or backslash.
func plainRun(b []byte, quote byte) (n int) {
	for n < len(b) && b[n] != quote && b[n] != '\\' {
		n++
	}
	return n
}

// finishValue turns what one value collected into a sqlValue.
func finishValue(field, token *strings.Builder, quoted bool) (v sqlValue) {
	var raw string
	var b []byte
	var err error
	var i int

	if quoted {
		v.Text = field.String()
		goto end
	}
	raw = token.String()
	// A charset introducer before a hex literal, such as _binary 0x4142.
	i = strings.Index(strings.ToLower(raw), "0x")
	if strings.HasPrefix(raw, "_") && i > 0 {
		raw = raw[i:]
	}
	switch {
	case strings.EqualFold(raw, "NULL"):
		v.Null = true
	case len(raw) > 2 && (raw[:2] == "0x" || raw[:2] == "0X"):
		b, err = hex.DecodeString(raw[2:])
		if err != nil {
			v.Text = raw
			goto end
		}
		v.Text = string(b)
	default:
		v.Text = raw
	}
end:
	field.Reset()
	token.Reset()
	return v
}

func unescape(c byte) (out byte) {
	switch c {
	case 'n':
		out = '\n'
	case 'r':
		out = '\r'
	case 't':
		out = '\t'
	case '0':
		out = 0
	case 'Z':
		out = 26
	case 'b':
		out = '\b'
	default:
		out = c
	}
	return out
}

// identAfter returns the identifier that starts after skipping n bytes and
// any spaces, without its quotes.
func identAfter(b []byte, n int) (name string) {
	var end int

	b = bytes.TrimLeft(b[n:], " \t")
	if len(b) == 0 {
		goto end
	}
	if b[0] == '`' || b[0] == '"' {
		end = bytes.IndexByte(b[1:], b[0])
		if end < 0 {
			goto end
		}
		name = string(b[1 : 1+end])
		goto end
	}
	end = bytes.IndexAny(b, " \t(\n")
	if end < 0 {
		end = len(b)
	}
	name = string(b[:end])
end:
	return name
}

// columnList returns the names in "`t` (`a`,`b`)" between INTO and VALUES.
func columnList(b []byte) (cols []string) {
	var open, closing int
	var part []byte

	open = bytes.IndexByte(b, '(')
	if open < 0 {
		goto end
	}
	closing = bytes.LastIndexByte(b, ')')
	if closing < open {
		goto end
	}
	for _, part = range bytes.Split(b[open+1:closing], []byte(",")) {
		part = bytes.Trim(bytes.TrimSpace(part), "`\"")
		cols = append(cols, string(part))
	}
end:
	return cols
}

func hasPrefixFold(b []byte, prefix string) bool {
	return len(b) >= len(prefix) && strings.EqualFold(string(b[:len(prefix)]), prefix)
}

// indexFold finds word in b ignoring case, stopping at the first '(' of a
// tuple only for VALUES lookups the caller makes.
func indexFold(b []byte, word string) (i int) {
	var limit int

	limit = len(b)
	if limit > 4096 {
		limit = 4096
	}
	i = bytes.Index(bytes.ToUpper(b[:limit]), []byte(word))
	return i
}

func containsString(list []string, s string) (found bool) {
	for _, item := range list {
		if item == s {
			found = true
			break
		}
	}
	return found
}
