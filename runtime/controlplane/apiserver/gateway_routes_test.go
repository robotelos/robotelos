// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/robotelos/robotelos/api/robotelos/controlplane/v1" // registers the descriptors
)

const controlPlanePackage = "robotelos.controlplane.v1"

// restRoute is one HTTP rule of package robotelos.controlplane.v1.
type restRoute struct {
	method string // HTTP verb
	path   string // the template, for example /api/v1/accounts/{account_id}
	body   string // the body field of the rule: "" none, "*" the whole message, else a field name
	rpc    string // /robotelos.controlplane.v1.Service/Method
}

// restRouteTable returns every HTTP rule of the Control API (additional bindings included), read from the
// descriptors and sorted, so that a table index means the same route in every run.
func restRouteTable() []restRoute {
	var routes []restRoute
	protoregistry.GlobalFiles.RangeFilesByPackage(controlPlanePackage, func(file protoreflect.FileDescriptor) bool {
		services := file.Services()
		for i := range services.Len() {
			methods := services.Get(i).Methods()
			for j := range methods.Len() {
				method := methods.Get(j)
				rule, ok := proto.GetExtension(method.Options(), annotations.E_Http).(*annotations.HttpRule)
				if !ok || rule == nil {
					continue
				}
				rpc := "/" + string(services.Get(i).FullName()) + "/" + string(method.Name())
				routes = append(routes, rulesOf(rule, rpc)...)
			}
		}
		return true
	})
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].path != routes[j].path {
			return routes[i].path < routes[j].path
		}
		return routes[i].method < routes[j].method
	})
	return routes
}

func rulesOf(rule *annotations.HttpRule, rpc string) []restRoute {
	var out []restRoute
	verb, path := "", ""
	switch p := rule.GetPattern().(type) {
	case *annotations.HttpRule_Get:
		verb, path = "GET", p.Get
	case *annotations.HttpRule_Put:
		verb, path = "PUT", p.Put
	case *annotations.HttpRule_Post:
		verb, path = "POST", p.Post
	case *annotations.HttpRule_Delete:
		verb, path = "DELETE", p.Delete
	case *annotations.HttpRule_Patch:
		verb, path = "PATCH", p.Patch
	case *annotations.HttpRule_Custom:
		verb, path = p.Custom.GetKind(), p.Custom.GetPath()
	}
	if verb != "" {
		out = append(out, restRoute{method: verb, path: path, body: rule.GetBody(), rpc: rpc})
	}
	for _, extra := range rule.GetAdditionalBindings() {
		out = append(out, rulesOf(extra, rpc)...)
	}
	return out
}

var pathVariable = regexp.MustCompile(`\{([^{}=]+)(?:=([^{}]*))?\}`)

// target expands the template of a route with values, one per variable in order of appearance (the last value
// is reused for more variables). Each * or ** of a variable's pattern is replaced by the escaped value. It
// returns the escaped and the unescaped path, and false when the result cannot be a path.
func (r restRoute) target(values []string) (escaped, plain string, ok bool) {
	n := 0
	escaped = pathVariable.ReplaceAllStringFunc(r.path, func(m string) string {
		parts := pathVariable.FindStringSubmatch(m)
		value := ""
		if len(values) > 0 {
			value = values[min(n, len(values)-1)]
		}
		n++
		escapedValue := url.PathEscape(value)
		pattern := parts[2]
		if pattern == "" {
			return escapedValue
		}
		return strings.NewReplacer("**", escapedValue, "*", escapedValue).Replace(pattern)
	})
	plain, err := url.PathUnescape(escaped)
	return escaped, plain, err == nil
}
