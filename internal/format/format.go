package format

import (
	"strings"

	"github.com/d2lang/d2/d2format"
	"github.com/d2lang/d2/d2parser"
)

func Format(code string) (string, error) {
	ast, err := d2parser.Parse("", strings.NewReader(code), nil)
	if err != nil {
		return "", err
	}
	return d2format.Format(ast), nil
}
