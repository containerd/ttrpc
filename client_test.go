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
	"errors"
	"net"
	"testing"
	"time"

	"github.com/containerd/ttrpc/internal"
)

func TestUserOnCloseWait(t *testing.T) {
	var (
		ctx, cancel    = context.WithDeadline(context.Background(), time.Now().Add(1*time.Minute))
		server         = mustServer(t)(NewServer())
		testImpl       = &testingServer{}
		addr, listener = newTestListener(t)
	)

	defer cancel()
	defer listener.Close()

	registerTestingService(server, testImpl)

	go server.Serve(ctx, listener)
	defer server.Shutdown(ctx)

	var (
		dataCh          = make(chan string)
		client, cleanup = newTestClient(t, addr,
			WithOnClose(func() {
				dataCh <- time.Now().String()
			}),
		)

		tp      internal.TestPayload
		tclient = newTestingClient(client)
	)

	if _, err := tclient.Test(ctx, &tp); err != nil {
		t.Fatal(err)
	}

	cleanup()

	fctx, fcancel := context.WithDeadline(ctx, time.Now().Add(1*time.Second))
	defer fcancel()
	if err := client.UserOnCloseWait(fctx); err == nil || err != context.DeadlineExceeded {
		t.Fatalf("expected error %v, but got %v", context.DeadlineExceeded, err)
	}

	<-dataCh

	if err := client.UserOnCloseWait(ctx); err != nil {
		t.Fatalf("expected error nil , but got %v", err)
	}
}

// blockingWriteConn signals on writeStarted when a Write begins. Combined with
// a peer that never reads, the Write blocks until the connection is closed.
type blockingWriteConn struct {
	net.Conn
	writeStarted chan struct{}
}

func (c *blockingWriteConn) Write(b []byte) (int, error) {
	select {
	case c.writeStarted <- struct{}{}:
	default:
	}
	return c.Conn.Write(b)
}

func TestClientSendLockHonorsContext(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(context.Context, *Client) error
	}{
		{
			name: "Call",
			call: func(ctx context.Context, c *Client) error {
				return c.Call(ctx, serviceName, "Test", &internal.TestPayload{}, &internal.TestPayload{})
			},
		},
		{
			name: "NewStream",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.NewStream(ctx, &StreamDesc{StreamingClient: true}, serviceName, "Test", nil)
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local, remote := net.Pipe()
			defer remote.Close()

			conn := &blockingWriteConn{Conn: local, writeStarted: make(chan struct{}, 1)}
			client := NewClient(conn)
			defer client.Close()

			// The first call has no deadline and blocks writing to a peer
			// that never reads, holding the client's send lock.
			go tc.call(context.Background(), client)
			select {
			case <-conn.writeStarted:
			case <-time.After(5 * time.Second):
				t.Fatal("first call did not start writing")
			}

			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			errCh := make(chan error, 1)
			go func() { errCh <- tc.call(ctx, client) }()

			select {
			case err := <-errCh:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected %v, got %v", context.DeadlineExceeded, err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("second call did not honor its context while waiting for the send lock")
			}
		})
	}
}
