package migrate

import (
	"gopkg.in/yaml.v3"
)

// frontMatter keeps its fields in the order they are set, so every page's
// front matter reads the same way.
type frontMatter struct {
	keys   []string
	values map[string]any
}

func newFrontMatter() *frontMatter {
	return &frontMatter{values: map[string]any{}}
}

// Set adds or replaces a field; empty strings and empty slices are skipped.
func (fm *frontMatter) Set(key string, value any) {
	if isEmpty(value) {
		fm.Delete(key)
		return
	}
	_, found := fm.values[key]
	if !found {
		fm.keys = append(fm.keys, key)
	}
	fm.values[key] = value
}

// Get returns a field's value.
func (fm *frontMatter) Get(key string) any {
	return fm.values[key]
}

// Delete removes a field.
func (fm *frontMatter) Delete(key string) {
	var keys []string
	var found bool

	_, found = fm.values[key]
	if !found {
		return
	}
	delete(fm.values, key)
	for _, k := range fm.keys {
		if k != key {
			keys = append(keys, k)
		}
	}
	fm.keys = keys
}

// Rename moves a field to a new name in the same place, replacing any field
// already called that.
func (fm *frontMatter) Rename(from, to string) {
	var v any
	var found bool

	v, found = fm.values[from]
	if !found || from == to {
		return
	}
	fm.Delete(to)
	delete(fm.values, from)
	fm.values[to] = v
	for i, k := range fm.keys {
		if k == from {
			fm.keys[i] = to
		}
	}
}

// MarshalYAML writes the fields in order.
func (fm *frontMatter) MarshalYAML() (out any, err error) {
	var node yaml.Node
	var k, v *yaml.Node

	node.Kind = yaml.MappingNode
	for _, key := range fm.keys {
		// Each pair needs its own nodes: the mapping keeps the pointers.
		k = &yaml.Node{}
		v = &yaml.Node{}
		err = k.Encode(key)
		if err != nil {
			goto end
		}
		err = v.Encode(fm.values[key])
		if err != nil {
			goto end
		}
		node.Content = append(node.Content, k, v)
	}
	out = &node
end:
	return out, err
}

func isEmpty(value any) (empty bool) {
	switch v := value.(type) {
	case nil:
		empty = true
	case string:
		empty = v == ""
	case []string:
		empty = len(v) == 0
	case int:
		empty = v == 0
	}
	return empty
}
