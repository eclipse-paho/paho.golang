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
	"sync"

	"github.com/eclipse/paho.golang/paho"
)

type TAHandler struct {
	sync.Mutex
	aliases []string // Note that index zero is unused (MQTT-3.3.2-8).
}

func NewTAHandler(max uint16) *TAHandler {
	return &TAHandler{
		aliases: make([]string, int(max)+1),
	}
}

// GetTopic will return the topic for a given alias number
func (t *TAHandler) GetTopic(a uint16) string {
	if a == 0 || int(a) >= len(t.aliases) {
		return ""
	}
	t.Lock()
	defer t.Unlock()

	return t.aliases[a]
}

// GetAlias will return the alias for a given topic string
func (t *TAHandler) GetAlias(topic string) uint16 {
	t.Lock()
	defer t.Unlock()
	return t.getAliasLocked(topic)
}

// getAliasLocked will return the alias for a given topic string - caller must hold t.Mutex
func (t *TAHandler) getAliasLocked(topic string) uint16 {
	for i, s := range t.aliases {
		if s == topic {
			return uint16(i)
		}
	}

	return 0
}

// SetAlias will request an alias number for a given string
func (t *TAHandler) SetAlias(topic string) uint16 {
	t.Lock()
	defer t.Unlock()
	return t.setAliasLocked(topic)
}

// setAliasLocked will request an alias number for a given string - caller must hold t.Mutex
// returns alias, or 0 if no alias available
func (t *TAHandler) setAliasLocked(topic string) uint16 {
	for i := 1; i < len(t.aliases); i++ {
		if t.aliases[i] == "" {
			t.aliases[i] = topic
			return uint16(i)
		}
	}

	return 0
}

// ResetAlias reassigns a given alias number for a new topic
func (t *TAHandler) ResetAlias(topic string, a uint16) {
	if a == 0 || int(a) >= len(t.aliases) {
		return
	}
	t.Lock()
	defer t.Unlock()

	t.aliases[a] = topic
}

// ResetAll resets all alias value.
// Since topic aliases are not carried over upon reconnection,
// ResetAll should be called during connection
func (t *TAHandler) ResetAll() {
	t.Lock()
	defer t.Unlock()

	clear(t.aliases)
}

// PublishHook is designed to be given to an MQTT client and will be executed
// before a publish is sent allowing it to modify the Properties of the packet.
// In this case it allows the Topic Alias Handler to automatically replace topic
// names with alias numbers. Callers must ensure that a publish establishing
// an alias reaches the broker before sending publishes that rely on it.
func (t *TAHandler) PublishHook(p *paho.Publish) {
	if p.Topic == "" {
		return // An alias-only publish uses an existing mapping.
	}
	if p.Properties != nil && p.Properties.TopicAlias != nil {
		// topic string is not empty and topic alias is set, reset the alias value.
		t.ResetAlias(p.Topic, *p.Properties.TopicAlias)
		return
	}

	t.Lock()
	defer t.Unlock()

	a := t.getAliasLocked(p.Topic)
	if a != 0 {
		p.Topic = "" // existing alias so we send empty topic
	} else {
		// we don't have an alias, try and get one
		a = t.setAliasLocked(p.Topic)
		if a == 0 {
			return
		}
	}
	if p.Properties == nil {
		p.Properties = &paho.PublishProperties{}
	}
	p.Properties.TopicAlias = paho.Uint16(a)
}
