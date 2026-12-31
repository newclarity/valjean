package wpsrc

import (
	"strconv"
	"strings"
)

// PHPArray is an array PHP serialized, in order.
type PHPArray []PHPItem

// PHPItem is one entry of a PHPArray. An integer key is kept as its digits.
type PHPItem struct {
	Key string
	// Value is a string, int, float64, bool, nil or PHPArray.
	Value any
}

// maxPHPDepth stops a damaged value from nesting without end.
const maxPHPDepth = 32

// ParsePHP reads a value PHP's serialize() wrote, as WordPress stores
// settings and image sizes. Objects aren't read. ok is false when s is
// anything else, such as a value a search and replace damaged.
func ParsePHP(s string) (v any, ok bool) {
	var rest string

	v, rest, ok = parsePHP(s, 0)
	ok = ok && rest == ""
	if !ok {
		v = nil
	}
	return v, ok
}

// Get is the value of a key, or nil.
func (a PHPArray) Get(key string) (v any) {
	for _, item := range a {
		if item.Key == key {
			v = item.Value
			break
		}
	}
	return v
}

// Array is an array inside this one, or nil.
func (a PHPArray) Array(key string) (sub PHPArray) {
	sub, _ = a.Get(key).(PHPArray)
	return sub
}

// Text is a string or whole number as text, or "".
func (a PHPArray) Text(key string) (s string) {
	switch v := a.Get(key).(type) {
	case string:
		s = v
	case int:
		s = strconv.Itoa(v)
	}
	return s
}

func parsePHP(s string, depth int) (v any, rest string, ok bool) {
	var field string
	var n int
	var err error

	if depth > maxPHPDepth || len(s) < 2 {
		goto end
	}
	if strings.HasPrefix(s, "N;") {
		rest, ok = s[2:], true
		goto end
	}
	if s[1] != ':' {
		goto end
	}
	switch s[0] {
	case 'i', 'b', 'd':
		field, rest, ok = strings.Cut(s[2:], ";")
		if !ok {
			goto end
		}
		v, ok = phpScalar(s[0], field)
	case 's':
		field, rest, ok = strings.Cut(s[2:], ":")
		n, err = strconv.Atoi(field)
		ok = ok && err == nil && n >= 0 && n <= len(rest)-3 && rest[0] == '"' && rest[n+1:n+3] == `";`
		if !ok {
			goto end
		}
		v, rest = rest[1:n+1], rest[n+3:]
	case 'a':
		field, rest, ok = strings.Cut(s[2:], ":{")
		n, err = strconv.Atoi(field)
		if !ok || err != nil {
			ok = false
			goto end
		}
		v, rest, ok = parsePHPItems(rest, n, depth)
	}
end:
	return v, rest, ok
}

func phpScalar(kind byte, field string) (v any, ok bool) {
	var err error

	switch kind {
	case 'i':
		v, err = strconv.Atoi(field)
	case 'd':
		v, err = strconv.ParseFloat(field, 64)
	default:
		v = field == "1"
	}
	return v, err == nil
}

func parsePHPItems(s string, n, depth int) (items PHPArray, rest string, ok bool) {
	var key, value any

	rest = s
	items = PHPArray{}
	for range n {
		key, rest, ok = parsePHP(rest, depth+1)
		if !ok {
			goto end
		}
		value, rest, ok = parsePHP(rest, depth+1)
		if !ok {
			goto end
		}
		switch k := key.(type) {
		case string:
			items = append(items, PHPItem{Key: k, Value: value})
		case int:
			items = append(items, PHPItem{Key: strconv.Itoa(k), Value: value})
		default:
			ok = false
			goto end
		}
	}
	rest, ok = strings.CutPrefix(rest, "}")
end:
	return items, rest, ok
}
