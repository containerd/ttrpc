/*
   Copyright The containerd Authors.

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
*/

package ttrpc

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/containerd/ttrpc/internal"
	"google.golang.org/grpc/status"
)

func Test_MethodFullNameGeneration(t *testing.T) {
	name := fullPath("test.v1.service", "Foo")
	expectedName := "/test.v1.service/Foo"
	if name != expectedName {
		t.Fatalf("Service name does not match. Expected: %q, Actual: %q", expectedName, name)
	}
}

// TestHandleDefersUnaryStart verifies that handle returns a start function
// without running the handler, so the caller can register the request first.
func TestHandleDefersUnaryStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ss := newServiceSet(defaultServerInterceptor)

		handlerStarted := false
		ss.register("test.service", &ServiceDesc{
			Methods: map[string]Method{
				"Echo": func(context.Context, func(any) error) (any, error) {
					handlerStarted = true
					return &internal.TestPayload{}, nil
				},
			},
		})

		responded := false
		respond := func(*status.Status, []byte, bool, bool) error {
			responded = true
			return nil
		}

		sh, start, err := ss.handle(t.Context(), &Request{
			Service: "test.service",
			Method:  "Echo",
		}, respond)
		if err != nil {
			t.Fatalf("handle returned error: %v", err)
		}
		if sh != nil {
			t.Fatal("unary method unexpectedly returned a stream handler")
		}
		if start == nil {
			t.Fatal("handle returned a nil start function")
		}

		// handle must not run the handler; only the caller's go start() may.
		synctest.Wait()
		if handlerStarted {
			t.Fatal("handler was started before start was called")
		}

		go start()
		synctest.Wait()
		if !handlerStarted {
			t.Fatal("handler did not run after start was called")
		}
		if !responded {
			t.Fatal("handler did not respond")
		}
	})
}

// TestHandleDefersStreamStart is the streaming counterpart of
// TestHandleDefersUnaryStart.
func TestHandleDefersStreamStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ss := newServiceSet(defaultServerInterceptor)

		handlerStarted := false
		ss.register("test.service", &ServiceDesc{
			Streams: map[string]Stream{
				"Stream": {
					Handler: func(context.Context, StreamServer) (any, error) {
						handlerStarted = true
						return &internal.TestPayload{}, nil
					},
					StreamingClient: true,
				},
			},
		})

		responded := false
		respond := func(*status.Status, []byte, bool, bool) error {
			responded = true
			return nil
		}

		sh, start, err := ss.handle(t.Context(), &Request{
			Service: "test.service",
			Method:  "Stream",
		}, respond)
		if err != nil {
			t.Fatalf("handle returned error: %v", err)
		}
		if sh == nil {
			t.Fatal("stream method did not return a stream handler")
		}
		if start == nil {
			t.Fatal("handle returned a nil start function")
		}

		// handle must not run the handler; only the caller's go start() may.
		synctest.Wait()
		if handlerStarted {
			t.Fatal("handler was started before start was called")
		}

		go start()
		synctest.Wait()
		if !handlerStarted {
			t.Fatal("handler did not run after start was called")
		}
		if !responded {
			t.Fatal("handler did not respond")
		}
	})
}
