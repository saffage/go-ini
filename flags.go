package ini

import (
	"reflect"
	"strings"
)

type options struct {
	key       string
	inline    bool
	omitempty bool
	commented bool
}

func parseTag(field reflect.StructField) (options options, err error) {
	tag := field.Tag.Get("ini")
	if tag == "" {
		return
	}

	name, flags, hasFlags := strings.Cut(field.Tag.Get("ini"), ",")
	options.key = strings.TrimSpace(name)

	if !hasFlags {
		return
	}

	flags = strings.TrimSpace(flags)
	if flags == "" {
		return
	}

	for _, flag := range strings.Split(flags, ",") {
		switch strings.TrimSpace(flag) {
		case "inline":
			options.inline = true
		case "omitempty":
			options.omitempty = true
		case "commented":
			options.commented = true
		}
	}
	return
}
