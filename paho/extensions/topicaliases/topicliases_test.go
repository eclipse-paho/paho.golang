/*
 * Copyright (c) 2024 Contributors to the Eclipse Foundation
 *
 *  All rights reserved. This program and the accompanying materials
 *  are made available under the terms of the Eclipse Public License v2.0
 *  and Eclipse Distribution License v1.0 which accompany this distribution.
 *
 * The Eclipse Public License is available at
 *    https://www.eclipse.org/legal/epl-2.0/
 *  and the Eclipse Distribution License is available at
 *    http://www.eclipse.org/org/documents/edl-v10.php.
 *
 *  SPDX-License-Identifier: EPL-2.0 OR BSD-3-Clause
 */

package topicaliases

import (
	"math"
	"sync"
	"testing"

	"github.com/eclipse/paho.golang/paho"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTAHandler_PublishHook(t *testing.T) {
	tests := []struct {
		name            string
		aliasMax        uint16
		aliases         []string
		p               *paho.Publish
		expected        *paho.Publish
		expectedAliases []string
	}{
		{
			name:     "has alias",
			aliasMax: 4,
			aliases:  []string{"", "", "", "test", ""},
			p: &paho.Publish{
				Topic: "test",
			},
			expected: &paho.Publish{
				Properties: &paho.PublishProperties{
					TopicAlias: paho.Uint16(3),
				},
			},
			expectedAliases: []string{"", "", "", "test", ""},
		},
		{
			name:     "reset alias",
			aliasMax: 4,
			aliases:  []string{"", "", "", "test", ""},
			p: &paho.Publish{
				Topic: "test2",
				Properties: &paho.PublishProperties{
					TopicAlias: paho.Uint16(3),
				},
			},
			expected: &paho.Publish{
				Topic: "test2",
				Properties: &paho.PublishProperties{
					TopicAlias: paho.Uint16(3),
				},
			},
			expectedAliases: []string{"", "", "", "test2", ""},
		},
		{
			name:     "no alias",
			aliasMax: 4,
			aliases:  []string{"", "", "", "", ""},
			p: &paho.Publish{
				Topic: "test",
			},
			expected: &paho.Publish{
				Topic: "test",
				Properties: &paho.PublishProperties{
					TopicAlias: paho.Uint16(1),
				},
			},
			expectedAliases: []string{"", "test", "", "", ""},
		},
		{
			name:     "properties no alias",
			aliasMax: 4,
			aliases:  []string{"", "", "", "", ""},
			p: &paho.Publish{
				Topic:      "test",
				Properties: &paho.PublishProperties{},
			},
			expected: &paho.Publish{
				Topic: "test",
				Properties: &paho.PublishProperties{
					TopicAlias: paho.Uint16(1),
				},
			},
			expectedAliases: []string{"", "test", "", "", ""},
		},
		{
			name:     "alias only preserves mapping",
			aliasMax: 1,
			aliases:  []string{"", "test"},
			p: &paho.Publish{
				Properties: &paho.PublishProperties{TopicAlias: paho.Uint16(1)},
			},
			expected: &paho.Publish{
				Properties: &paho.PublishProperties{TopicAlias: paho.Uint16(1)},
			},
			expectedAliases: []string{"", "test"},
		},
		{
			name:     "no alias free",
			aliasMax: 1,
			aliases:  []string{"", "full"},
			p: &paho.Publish{
				Topic: "test",
			},
			expected: &paho.Publish{
				Topic: "test",
			},
			expectedAliases: []string{"", "full"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ta := NewTAHandler(tt.aliasMax)
			copy(ta.aliases, tt.aliases)
			ta.PublishHook(tt.p)
			assert.Equal(t, tt.expected, tt.p)
			assert.Equal(t, tt.expectedAliases, ta.aliases)
		})
	}
}

func TestTAHandler_AliasBounds(t *testing.T) {
	disabled := NewTAHandler(0)
	assert.Zero(t, disabled.SetAlias("topic"))
	assert.Empty(t, disabled.GetTopic(1))

	ta := NewTAHandler(1)
	assert.Equal(t, uint16(1), ta.SetAlias("first"))
	ta.ResetAlias("invalid", 0)
	ta.ResetAlias("invalid", 2)
	assert.Empty(t, ta.GetTopic(0))
	assert.Empty(t, ta.GetTopic(2))
	assert.Equal(t, "first", ta.GetTopic(1))
	assert.Zero(t, ta.SetAlias("second"))

	ta = NewTAHandler(math.MaxUint16)
	for i := 1; i < math.MaxUint16; i++ {
		ta.ResetAlias("occupied", uint16(i))
	}
	require.Equal(t, uint16(math.MaxUint16), ta.SetAlias("last"))
	assert.Equal(t, "last", ta.GetTopic(math.MaxUint16))
	assert.Zero(t, ta.SetAlias("overflow"))
	assert.Empty(t, ta.aliases[0])
}

func TestTAHandler_ConcurrentPublishHook(t *testing.T) {
	const publishers = 16
	ta := NewTAHandler(publishers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	var publishes [publishers]paho.Publish
	for i := range publishes {
		wg.Go(func() {
			<-start
			ta.GetAlias("shared")
			publishes[i].Topic = "shared"
			ta.PublishHook(&publishes[i])
		})
	}
	close(start)
	wg.Wait()

	withTopic := 0
	for _, p := range publishes {
		require.NotNil(t, p.Properties)
		require.Equal(t, paho.Uint16(1), p.Properties.TopicAlias)
		if p.Topic == "shared" {
			withTopic++
		}
	}
	assert.Equal(t, 1, withTopic)
}
