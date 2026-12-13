package version

import (
	"bytes"
	"testing"
)

func TestPrintIfRequested(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{args: []string{"-version"}, want: "dev\n"},
		{args: []string{"--version"}, want: "dev\n"},
		{args: nil},
		{args: []string{"serve"}},
	} {
		var out bytes.Buffer
		printed := PrintIfRequested(tt.args, &out)
		if out.String() != tt.want || printed != (tt.want != "") {
			t.Errorf("%v: printed = %t, output = %q", tt.args, printed, out.String())
		}
	}
}
