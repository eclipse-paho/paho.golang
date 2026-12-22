/*
 * Copyright (c) 2026 Contributors to the Eclipse Foundation
 *
 * All rights reserved. This program and the accompanying materials
 * are made available under the terms of the Eclipse Public License v2.0
 * and Eclipse Distribution License v1.0 which accompany this distribution.
 *
 * The Eclipse Public License is available at
 *    https://www.eclipse.org/legal/epl-2.0/
 * and the Eclipse Distribution License is available at
 *    http://www.eclipse.org/org/documents/edl-v10.php.
 *
 * AI Disclosure: This file was largely generated using Anthropic Claude and
 * refined through review. The AI-generated portions are made available under
 * CC0-1.0, rather than the project licences above. Existing and
 * human-authored portions retain their applicable licences.
 *
 * SPDX-License-Identifier: (EPL-2.0 OR BSD-3-Clause) AND CC0-1.0
 * Assisted-by: Anthropic Claude Opus 5.5
 */

package paho

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eclipse/paho.golang/packets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestClientMaximumPacketSize checks that a packet from the server larger than the Maximum Packet Size the client
// sent in CONNECT is not processed, and that the client disconnects with reason code 0x95 (Packet too large).
func TestClientMaximumPacketSize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		clientConn, brokerConn := net.Pipe()
		broker := packets.NewThreadSafeConn(brokerConn)
		received := make(chan *packets.ControlPacket, 4)
		brokerDone := make(chan struct{})
		go func() {
			defer close(brokerDone)
			defer close(received)
			for {
				p, err := packets.ReadPacket(broker)
				if err != nil {
					return
				}
				if p.Type == packets.CONNECT {
					if _, err := (&packets.Connack{Properties: &packets.Properties{}}).WriteTo(broker); err != nil {
						return
					}
					continue
				}
				received <- p
			}
		}()

		delivered := make(chan *Publish, 4)
		clientErrors := make(chan error, 4)
		c := NewClient(ClientConfig{
			Conn: packets.NewThreadSafeConn(clientConn),
			OnPublishReceived: []func(PublishReceived) (bool, error){func(pr PublishReceived) (bool, error) {
				delivered <- pr.Packet
				return true, nil
			}},
			OnClientError: func(err error) { clientErrors <- err },
		})
		_, err := c.Connect(context.Background(), &Connect{
			ClientID:   "maxpacketsize",
			Properties: &ConnectProperties{MaximumPacketSize: Uint32(64)},
		})
		require.NoError(t, err)
		t.Cleanup(func() {
			c.close()
			_ = broker.Close()
			<-brokerDone
		})

		// A packet within the limit is delivered.
		_, err = (&packets.Publish{Topic: "small", Payload: []byte("ok"), Properties: &packets.Properties{}}).WriteTo(broker)
		require.NoError(t, err)
		select {
		case p := <-delivered:
			assert.Equal(t, "small", p.Topic)
		case <-time.After(time.Second):
			t.Fatal("PUBLISH within the limit was not delivered")
		}

		// A packet over the limit is rejected. The client stops reading after the fixed header, so the rest of the
		// write only finishes (with an error) once the connection is closed.
		go func() {
			big := &packets.Publish{Topic: "big", Payload: []byte(strings.Repeat("x", 100)), Properties: &packets.Properties{}}
			_, _ = big.WriteTo(broker)
		}()

		select {
		case p := <-received:
			require.NotNil(t, p, "connection closed before DISCONNECT")
			require.Equal(t, packets.DISCONNECT, p.Type)
			assert.Equal(t, byte(packets.DisconnectPacketTooLarge), p.Content.(*packets.Disconnect).ReasonCode)
		case <-time.After(time.Second):
			t.Fatal("client did not send DISCONNECT")
		}
		select {
		case <-c.Done():
		case <-time.After(time.Second):
			t.Fatal("client did not shut down")
		}
		select {
		case err := <-clientErrors:
			assert.True(t, errors.Is(err, packets.ErrPacketTooLarge), "unexpected error: %v", err)
		case <-time.After(time.Second):
			t.Fatal("error was not reported")
		}
		synctest.Wait()
		assert.Empty(t, delivered, "oversize PUBLISH reached an application callback")
	})
}

// TestClientMaximumPacketSizeDisconnectFitsServerLimit checks that the 0x95 DISCONNECT the client sends is not larger
// than the Maximum Packet Size the server gave in CONNACK.
func TestClientMaximumPacketSizeDisconnectFitsServerLimit(t *testing.T) {
	const serverMaximumPacketSize = 16
	synctest.Test(t, func(t *testing.T) {
		clientConn, brokerConn := net.Pipe()
		broker := packets.NewThreadSafeConn(brokerConn)
		received := make(chan *packets.ControlPacket, 4)
		brokerDone := make(chan struct{})
		go func() {
			defer close(brokerDone)
			defer close(received)
			for {
				p, err := packets.ReadPacket(broker)
				if err != nil {
					return
				}
				if p.Type == packets.CONNECT {
					ca := &packets.Connack{Properties: &packets.Properties{MaximumPacketSize: Uint32(serverMaximumPacketSize)}}
					if _, err := ca.WriteTo(broker); err != nil {
						return
					}
					continue
				}
				received <- p
			}
		}()

		c := NewClient(ClientConfig{
			Conn:          packets.NewThreadSafeConn(clientConn),
			OnClientError: func(error) {},
		})
		_, err := c.Connect(context.Background(), &Connect{
			ClientID:   "maxpacketsize",
			Properties: &ConnectProperties{MaximumPacketSize: Uint32(64)},
		})
		require.NoError(t, err)
		t.Cleanup(func() {
			c.close()
			_ = broker.Close()
			<-brokerDone
		})

		go func() {
			big := &packets.Publish{Topic: "big", Payload: []byte(strings.Repeat("x", 100)), Properties: &packets.Properties{}}
			_, _ = big.WriteTo(broker)
		}()

		select {
		case p := <-received:
			require.NotNil(t, p, "connection closed before DISCONNECT")
			require.Equal(t, packets.DISCONNECT, p.Type)
			assert.Equal(t, byte(packets.DisconnectPacketTooLarge), p.Content.(*packets.Disconnect).ReasonCode)
			var buf bytes.Buffer
			n, err := p.WriteTo(&buf)
			require.NoError(t, err)
			assert.LessOrEqual(t, n, int64(serverMaximumPacketSize), "DISCONNECT is larger than the server's Maximum Packet Size")
		case <-time.After(time.Second):
			t.Fatal("client did not send DISCONNECT")
		}
		select {
		case <-c.Done():
		case <-time.After(time.Second):
			t.Fatal("client did not shut down")
		}
	})
}

// TestClientMaximumPacketSizeConnack checks that a CONNACK larger than the client's Maximum Packet Size makes Connect
// fail with ErrPacketTooLarge, and that the client sends DISCONNECT with reason code 0x95 before closing.
func TestClientMaximumPacketSizeConnack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		clientConn, brokerConn := net.Pipe()
		broker := packets.NewThreadSafeConn(brokerConn)
		received := make(chan *packets.ControlPacket, 4)
		brokerDone := make(chan struct{})
		go func() {
			defer close(brokerDone)
			defer close(received)
			for {
				p, err := packets.ReadPacket(broker)
				if err != nil {
					return
				}
				if p.Type == packets.CONNECT {
					// The client stops reading after the fixed header, so write the CONNACK separately.
					go func() {
						ca := &packets.Connack{Properties: &packets.Properties{ReasonString: strings.Repeat("x", 100)}}
						_, _ = ca.WriteTo(broker)
					}()
					continue
				}
				received <- p
			}
		}()

		c := NewClient(ClientConfig{
			Conn:          packets.NewThreadSafeConn(clientConn),
			OnClientError: func(error) {},
		})
		_, err := c.Connect(context.Background(), &Connect{
			ClientID:   "maxpacketsize",
			Properties: &ConnectProperties{MaximumPacketSize: Uint32(64)},
		})
		require.Error(t, err)
		assert.True(t, errors.Is(err, packets.ErrPacketTooLarge), "unexpected error: %v", err)

		select {
		case p, ok := <-received:
			require.True(t, ok, "connection closed without DISCONNECT")
			require.Equal(t, packets.DISCONNECT, p.Type)
			assert.Equal(t, byte(packets.DisconnectPacketTooLarge), p.Content.(*packets.Disconnect).ReasonCode)
		case <-time.After(time.Second):
			t.Fatal("client did not send DISCONNECT")
		}
		_ = broker.Close()
		<-brokerDone
	})
}
