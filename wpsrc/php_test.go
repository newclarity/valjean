package wpsrc

import (
	"reflect"
	"testing"
)

func TestParsePHP(t *testing.T) {
	got, ok := ParsePHP(`a:4:{s:5:"title";s:5:"a";é";i:2;i:-7;s:2:"on";b:1;s:3:"sub";a:1:{i:0;N;}}`)
	want := PHPArray{{"title", `a";é`}, {"2", -7}, {"on", true}, {"sub", PHPArray{{"0", nil}}}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, %v", got, ok)
	}
	if a := got.(PHPArray); a.Text("2") != "-7" || a.Array("sub") == nil || a.Array("title") != nil {
		t.Errorf("accessors failed on %#v", a)
	}
	for _, bad := range []string{
		"", "x", "s:9:\"short\";", "a:2:{i:0;i:1;}", "a:1:{i:0;i:1;", "s:-1:\"\";", "i:x;", `O:3:"Foo":0:{}`, "i:1;i:2;",
		"a:99999999:{", "s:1:", "s:0:\"",
	} {
		if v, ok := ParsePHP(bad); ok {
			t.Errorf("ParsePHP(%q) = %#v, want a failure", bad, v)
		}
	}
}
