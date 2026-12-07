// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"context"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// GatewayOptions are the options every REST gateway of the Control API is built with, so that the pages' gateway and
// the one the tests use answer the same.
func GatewayOptions() []runtime.ServeMuxOption {
	return []runtime.ServeMuxOption{
		runtime.WithMiddlewares(refuseInvalidText),
		runtime.WithRoutingErrorHandler(routingError),
		runtime.WithMarshalerOption(runtime.MIMEWildcard, singleValueMarshaler()),
	}
}

// routingError answers 405 to a known path with a verb it does not take. grpc-gateway answers that with 501 by
// default. Every other status goes to the default handler, so 404 stays code 5 and the body keeps its shape.
//
// Known gap: RFC 9110 requires an Allow header on a 405. The gateway keeps its handlers private, so the verbs a path
// takes are not at hand; the header is left out.
func routingError(ctx context.Context, mux *runtime.ServeMux, m runtime.Marshaler, w http.ResponseWriter, r *http.Request, httpStatus int) {
	if httpStatus == http.StatusMethodNotAllowed {
		runtime.HTTPError(ctx, mux, m, w, r, &runtime.HTTPStatusError{
			HTTPStatus: http.StatusMethodNotAllowed,
			Err:        status.Error(codes.Unimplemented, http.StatusText(http.StatusMethodNotAllowed)),
		})
		return
	}
	runtime.DefaultRoutingErrorHandler(ctx, mux, m, w, r, httpStatus)
}

// singleValueMarshaler is the grpc-gateway default marshaler (zero fields emitted, unknown fields discarded: the web
// app and the TypeScript SDK rely on both) with one change: a body must be exactly one JSON value. The default
// decoder reads the first value and ignores the rest, so "{}0" was accepted.
func singleValueMarshaler() runtime.Marshaler {
	return singleValue{HTTPBodyMarshaler: &runtime.HTTPBodyMarshaler{
		Marshaler: &runtime.JSONPb{
			EmitUnpopulated: true,
			DiscardUnknown:  true,
		},
	}}
}

type singleValue struct{ *runtime.HTTPBodyMarshaler }

func (m singleValue) NewDecoder(r io.Reader) runtime.Decoder {
	return singleValueDecoder{m.HTTPBodyMarshaler.NewDecoder(r)}
}

type singleValueDecoder struct{ runtime.Decoder }

var errTrailingData = errors.New("the body holds data after its JSON value")

// Decode passes the first error through unchanged, io.EOF of an empty body included: the generated code skips the
// error check on io.EOF. After a value, the decoder must be at the end of the body.
func (d singleValueDecoder) Decode(v any) error {
	if err := d.Decoder.Decode(v); err != nil {
		//nolint:wrapcheck // the generated handler tests this error for io.EOF; wrapping it would refuse an empty body
		return err
	}
	wrapper, ok := d.Decoder.(runtime.DecoderWrapper)
	if !ok {
		return errors.New("the JSON decoder cannot check the end of the body")
	}
	if _, err := wrapper.Token(); !errors.Is(err, io.EOF) {
		return errTrailingData
	}
	return nil
}

// refuseInvalidText answers 400 to a request whose path parameters or query hold text that is not valid UTF-8 (a path
// ending in %ff). Without it the text would reach the gRPC client, which cannot marshal it, and the caller would get a
// 500 for what is its own mistake.
func refuseInvalidText(next runtime.HandlerFunc) runtime.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request, pathParams map[string]string) {
		valid := true
		for _, v := range pathParams {
			valid = valid && utf8.ValidString(v)
		}
		for k, values := range r.URL.Query() {
			valid = valid && utf8.ValidString(k)
			for _, v := range values {
				valid = valid && utf8.ValidString(v)
			}
		}
		if !valid {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":3,"message":"the request contains text that is not valid UTF-8","details":[]}`))
			return
		}
		next(w, r, pathParams)
	}
}
