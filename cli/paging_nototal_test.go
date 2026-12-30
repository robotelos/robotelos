// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func TestPageFooterWithATotalIsUnchanged(t *testing.T) {
	var b bytes.Buffer
	if err := pageFooter(&b, 2, 5, "t9"); err != nil {
		t.Fatal(err)
	}
	if want := "2 of 5 shown\nnext page: --page-token t9\n"; b.String() != want {
		t.Errorf("footer = %q, want %q", b.String(), want)
	}
	b.Reset()
	if err := pageFooter(&b, 5, 5, ""); err != nil || b.String() != "5 of 5 shown\n" {
		t.Errorf("last footer = %q, %v", b.String(), err)
	}
}

func TestPageFooterWithoutATotal(t *testing.T) {
	var b bytes.Buffer
	if err := pageFooterNoTotal(&b, 3, ""); err != nil || b.Len() != 0 {
		t.Errorf("no next token: output %q, err %v; want nothing", b.String(), err)
	}
	if err := pageFooterNoTotal(&b, 50, "t2"); err != nil {
		t.Fatal(err)
	}
	if want := "50 shown\nnext page: --page-token t2\n"; b.String() != want {
		t.Errorf("footer = %q, want %q", b.String(), want)
	}
}

func TestListFlagsRegisterKeepsOrderByAndTheBoundOf100(t *testing.T) {
	var lf listFlags
	f := pflag.NewFlagSet("x", pflag.ContinueOnError)
	lf.register(f, "name")
	if f.Lookup("order-by") == nil || !strings.Contains(f.Lookup("page-size").Usage, "100 at most") {
		t.Error("register lost --order-by or changed the page size bound")
	}
	var ev listFlags
	g := pflag.NewFlagSet("y", pflag.ContinueOnError)
	ev.registerPaging(g, 200)
	if g.Lookup("order-by") != nil || !strings.Contains(g.Lookup("page-size").Usage, "200 at most") {
		t.Error("registerPaging must not add --order-by and must say 200")
	}
}
