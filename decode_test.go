package ini_test

import (
	"reflect"
	"testing"

	"github.com/saffage/go-ini"
)

// FIXME: this test is flaky because map is unordered.
// func TestMarshalUnmarshalMap(t *testing.T) {
// 	data := map[string]map[string]any{
// 		"Video": {
// 			"width":      1024,
// 			"height":     768,
// 			"fullscreen": true,
// 		},
// 	}
// 	t.Run("map", func(t *testing.T) {
// 		const expect = "[Video]\nwidth=1024\nheight=768\nfullscreen=true\n"
// 		testMarshal(t, expect, data)
// 	})
// }

func TestMarshalUnmarshal(t *testing.T) {
	type A struct {
		String string  `ini:"string"`
		Array  []byte  `ini:"array"`
		Int    int     `ini:"int"`
		Float  float32 `ini:"float"`
		Bool   bool    `ini:"bool"`
	}
	type B struct {
		String string
		Array  []byte
		Int    int
	}
	type C struct {
		B     `ini:",inline"`
		Float float32
		Bool  bool
	}
	type file struct {
		A
		C
	}

	var (
		f1, f2 file
		err    error
		b      []byte
	)

	f1 = file{
		A: A{
			Int:    100,
			Float:  0.15,
			String: "🎉",
			Array:  []byte{10, 20, 30},
			Bool:   true,
		},
	}

	b, err = ini.Marshal(f1)
	if err != nil {
		t.Error(err)
	}
	t.Logf("encoded data:\n%s", string(b))

	err = ini.Unmarshal(b, &f2)
	if err != nil {
		t.Error(err)
	}
	t.Logf("decoded data:\n%#v", f2)

	if !reflect.DeepEqual(f2, f1) {
		t.Errorf(
			"unmarshaled file does not match to the source data\n"+
				"src: %+v\n"+
				"got: %+v\n",
			f1,
			f2,
		)
	}
}

func TestUnmarshalBlankLinesAndNUL(t *testing.T) {
	type Section struct {
		Name string `ini:"name"`
		Num  int    `ini:"num"`
	}
	type Config struct {
		Section Section `ini:"section"`
	}

	t.Run("blank lines and leading spaces", func(t *testing.T) {
		input := "\n\r\n   \n  [section]\n\n  name = \"hello\"\n\n  num = 42\n   \n"
		var cfg Config
		if err := ini.Unmarshal([]byte(input), &cfg); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Section.Name != "hello" || cfg.Section.Num != 42 {
			t.Fatalf("unexpected result: %+v", cfg)
		}
	})

	t.Run("embedded NUL byte in quoted string and comment", func(t *testing.T) {
		input := "[section]\n; comment\x00rest\nname = \"a\x00b\"\n"
		var cfg Config
		if err := ini.Unmarshal([]byte(input), &cfg); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Section.Name != "a\x00b" {
			t.Fatalf("unexpected name: %q", cfg.Section.Name)
		}
	})
}

func TestUnmarshalString(t *testing.T) {
	type Section struct {
		Item string
		List []string
	}
	type Config struct {
		Sec Section
	}

	stringItems := []string{
		"",
		"plain",
		"it's",
		`back\slash`,
		`\'`,
		"a, b",
		`say "hi"`,
		"  spaces  ",
		"line\nbreak",
		"tab\there",
		"🎉",
		"; not a comment",
	}

	for _, s := range stringItems {
		src := Config{Sec: Section{Item: s, List: []string{s, "x,y", s}}}
		b, err := ini.Marshal(src)
		if err != nil {
			t.Fatalf("%q: marshal: %v", s, err)
		}
		var dst Config
		if err := ini.Unmarshal(b, &dst); err != nil {
			t.Fatalf("%q: unmarshal: %v\ninput:\n%s", s, err, b)
		}
		if dst.Sec.Item != s {
			t.Errorf("%q: item %q\ninput:\n%s", s, dst.Sec.Item, b)
		}
		if !reflect.DeepEqual(dst.Sec.List, src.Sec.List) {
			t.Errorf("%q: list %q\ninput:\n%s", s, dst.Sec.List, b)
		}
	}
}
