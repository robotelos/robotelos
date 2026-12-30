// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/pflag"
)

// maxAllPages bounds --all: 100 pages of at most 100 rows. A list longer than that is read by narrowing it with --query
// or by following the page tokens by hand.
const maxAllPages = 100

// listFlags are the flags every list command of the CLI shares: the paging and the order of the Control API (AIP-158
// and AIP-132), and --all, which follows the page tokens.
type listFlags struct {
	size, token, orderBy stringFlag
	all                  bool
}

func (l *listFlags) register(f *pflag.FlagSet, orderFields string) {
	l.registerPaging(f, 100)
	f.Var(&l.orderBy, "order-by", "the order, "+orderFields+"; each field may be followed by asc or desc, separated by commas")
}

// registerPaging registers --page-size (the server takes maxSize rows at most), --page-token and --all, without
// --order-by: for the lists whose request has no order.
func (l *listFlags) registerPaging(f *pflag.FlagSet, maxSize int) {
	f.Var(&l.size, "page-size", fmt.Sprintf("rows per page: 50 when not given, %d at most", maxSize))
	f.Var(&l.token, "page-token", "continue after the page that printed this token")
	f.BoolVar(&l.all, "all", false, fmt.Sprintf("follow the page tokens and print every row (at most %d pages)", maxAllPages))
}

// pageSizeOr is the page size asked for, or def when --page-size was not given or is 0.
func (l *listFlags) pageSizeOr(def int32) (int32, error) {
	n, err := l.pageSize()
	if n == 0 {
		n = def
	}
	return n, err
}

// pageSize checks --page-size before any connection is opened.
func (l *listFlags) pageSize() (int32, error) {
	if !l.size.set {
		return 0, nil
	}
	n, err := strconv.ParseInt(l.size.value, 10, 32)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("--page-size %q is not a whole number of 0 or more", l.size.value)
	}
	return int32(n), nil
}

// pageResult is what one call of a list returns, whatever the list: its rows, the token of the next page and the total.
type pageResult[T any] struct {
	rows  []T
	next  string
	total int32
}

// readPages calls fetch for the first page, and with --all for every page after it, and returns the rows of all of them
// with the token of the page after the last one read (empty when the list ended) and the total.
func readPages[T any](all bool, token string, fetch func(token string) (pageResult[T], error)) (pageResult[T], error) {
	return readPagesAdvice(all, token, "narrow it with --query or follow --page-token by hand", fetch)
}

// readPagesAdvice is readPages with its own advice for a list longer than --all reads, for the lists that have no --query.
func readPagesAdvice[T any](all bool, token, advice string, fetch func(token string) (pageResult[T], error)) (pageResult[T], error) {
	var out pageResult[T]
	for n := 1; ; n++ {
		got, err := fetch(token)
		if err != nil {
			return pageResult[T]{}, err
		}
		out.rows = append(out.rows, got.rows...)
		out.next, out.total = got.next, got.total
		if !all || got.next == "" {
			return out, nil
		}
		if n == maxAllPages {
			return pageResult[T]{}, fmt.Errorf("the list has more than %d pages: %s", maxAllPages, advice)
		}
		token = got.next
	}
}

// pageFooter says how much of the list a page shows and how to continue.
func pageFooter(w io.Writer, shown int, total int32, next string) error {
	_, err := fmt.Fprintf(w, "%d of %d shown\n", shown, total)
	if err != nil || next == "" {
		return err
	}
	_, err = fmt.Fprintf(w, "next page: --page-token %s\n", next)
	return err
}

// pageFooterNoTotal is pageFooter for a list whose server gives no total: nothing when the list ended, else the rows shown
// and how to continue.
func pageFooterNoTotal(w io.Writer, shown int, next string) error {
	if next == "" {
		return nil
	}
	_, err := fmt.Fprintf(w, "%d shown\nnext page: --page-token %s\n", shown, next)
	return err
}

// allPages reads every page of a list for a command that needs the whole list (resolving a name, an apply): there is no
// way to ask for less, and the bound of readPages applies.
func allPages[T any](ctx context.Context, fetch func(ctx context.Context, token string) (pageResult[T], error)) ([]T, error) {
	got, err := readPages(true, "", func(token string) (pageResult[T], error) { return fetch(ctx, token) })
	if err != nil {
		return nil, err
	}
	if got.next != "" {
		return nil, errors.New("the list did not end")
	}
	return got.rows, nil
}
