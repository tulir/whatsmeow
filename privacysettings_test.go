// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"sync"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestParsePrivacySettingsPopulatesNewSettings(t *testing.T) {
	cli := &Client{Log: waLog.Noop}
	settings := types.PrivacySettings{
		GroupAdd: types.PrivacySettingContacts,
		LastSeen: types.PrivacySettingAll,
	}
	node := waBinary.Node{
		Tag: "privacy",
		Content: []waBinary.Node{
			{Tag: "ignored", Attrs: waBinary.Attrs{"name": "groupadd", "value": "none"}},
			{Tag: "category", Attrs: waBinary.Attrs{"name": "last", "value": "none"}},
			{Tag: "category", Attrs: waBinary.Attrs{"name": "messages", "value": "contacts"}},
			{Tag: "category", Attrs: waBinary.Attrs{"name": "defense", "value": "on_standard"}},
			{Tag: "category", Attrs: waBinary.Attrs{"name": "stickers", "value": "none"}},
		},
	}

	evt := cli.parsePrivacySettings(&node, &settings)

	expected := types.PrivacySettings{
		GroupAdd: types.PrivacySettingContacts,
		LastSeen: types.PrivacySettingNone,
		Messages: types.PrivacySettingContacts,
		Defense:  types.PrivacySettingOnStandard,
		Stickers: types.PrivacySettingNone,
	}
	if settings != expected {
		t.Fatalf("settings = %+v, want %+v", settings, expected)
	}
	if evt.NewSettings != expected {
		t.Fatalf("evt.NewSettings = %+v, want %+v", evt.NewSettings, expected)
	}
	if evt.GroupAddChanged || !evt.LastSeenChanged || !evt.MessagesChanged || !evt.DefenseChanged || !evt.StickersChanged {
		t.Fatalf("unexpected changed flags: %+v", evt)
	}
}

func TestHandlePrivacySettingsNotificationDoesNotMutateCachedSettings(t *testing.T) {
	cli := &Client{Log: waLog.Noop}
	initial := &types.PrivacySettings{
		GroupAdd: types.PrivacySettingAll,
		LastSeen: types.PrivacySettingAll,
	}
	cli.privacySettingsCache.Store(initial)

	var gotEvt *events.PrivacySettings
	cli.AddEventHandler(func(rawEvt any) {
		if evt, ok := rawEvt.(*events.PrivacySettings); ok {
			gotEvt = evt
		}
	})

	ctx := context.Background()
	before, err := cli.TryFetchPrivacySettings(ctx, false)
	if err != nil {
		t.Fatalf("TryFetchPrivacySettings failed: %v", err)
	}

	node := waBinary.Node{
		Tag: "privacy",
		Content: []waBinary.Node{
			{Tag: "category", Attrs: waBinary.Attrs{"name": "last", "value": "none"}},
		},
	}
	cli.handlePrivacySettingsNotification(ctx, &node)

	if before.LastSeen != types.PrivacySettingAll {
		t.Fatalf("previously cached settings mutated in place: got %q, want %q", before.LastSeen, types.PrivacySettingAll)
	}

	after, err := cli.TryFetchPrivacySettings(ctx, false)
	if err != nil {
		t.Fatalf("TryFetchPrivacySettings failed: %v", err)
	}
	if after == before {
		t.Fatal("expected updated cache entry to be a new pointer")
	}
	expected := types.PrivacySettings{
		GroupAdd: types.PrivacySettingAll,
		LastSeen: types.PrivacySettingNone,
	}
	if *after != expected {
		t.Fatalf("cached settings = %+v, want %+v", *after, expected)
	}
	if gotEvt == nil {
		t.Fatal("expected PrivacySettings event to be dispatched")
	}
	if !gotEvt.LastSeenChanged || gotEvt.GroupAddChanged {
		t.Fatalf("unexpected changed flags: %+v", gotEvt)
	}
	if gotEvt.NewSettings != expected {
		t.Fatalf("event NewSettings = %+v, want %+v", gotEvt.NewSettings, expected)
	}
}

func TestHandlePrivacySettingsNotificationConcurrentReads(t *testing.T) {
	cli := &Client{Log: waLog.Noop}
	cli.privacySettingsCache.Store(&types.PrivacySettings{
		GroupAdd: types.PrivacySettingAll,
		LastSeen: types.PrivacySettingAll,
	})

	ctx := context.Background()
	nodes := []waBinary.Node{
		{
			Tag: "privacy",
			Content: []waBinary.Node{
				{Tag: "category", Attrs: waBinary.Attrs{"name": "last", "value": "none"}},
			},
		},
		{
			Tag: "privacy",
			Content: []waBinary.Node{
				{Tag: "category", Attrs: waBinary.Attrs{"name": "last", "value": "all"}},
			},
		},
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 200 {
			cli.handlePrivacySettingsNotification(ctx, &nodes[i%len(nodes)])
		}
	}()
	go func() {
		defer wg.Done()
		for range 200 {
			got := cli.GetPrivacySettings(ctx)
			if got.GroupAdd != types.PrivacySettingAll {
				t.Errorf("unexpected GroupAdd: %q", got.GroupAdd)
				return
			}
		}
	}()
	wg.Wait()
}

func TestApplyPrivacySettingAllTypes(t *testing.T) {
	tests := []struct {
		name      types.PrivacySettingType
		value     types.PrivacySetting
		getField  func(types.PrivacySettings) types.PrivacySetting
		getChange func(events.PrivacySettings) bool
	}{
		{
			name:      types.PrivacySettingTypeGroupAdd,
			value:     types.PrivacySettingContacts,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.GroupAdd },
			getChange: func(e events.PrivacySettings) bool { return e.GroupAddChanged },
		},
		{
			name:      types.PrivacySettingTypeLastSeen,
			value:     types.PrivacySettingNone,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.LastSeen },
			getChange: func(e events.PrivacySettings) bool { return e.LastSeenChanged },
		},
		{
			name:      types.PrivacySettingTypeStatus,
			value:     types.PrivacySettingContactBlacklist,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.Status },
			getChange: func(e events.PrivacySettings) bool { return e.StatusChanged },
		},
		{
			name:      types.PrivacySettingTypeProfile,
			value:     types.PrivacySettingAll,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.Profile },
			getChange: func(e events.PrivacySettings) bool { return e.ProfileChanged },
		},
		{
			name:      types.PrivacySettingTypeReadReceipts,
			value:     types.PrivacySettingNone,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.ReadReceipts },
			getChange: func(e events.PrivacySettings) bool { return e.ReadReceiptsChanged },
		},
		{
			name:      types.PrivacySettingTypeOnline,
			value:     types.PrivacySettingMatchLastSeen,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.Online },
			getChange: func(e events.PrivacySettings) bool { return e.OnlineChanged },
		},
		{
			name:      types.PrivacySettingTypeCallAdd,
			value:     types.PrivacySettingKnown,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.CallAdd },
			getChange: func(e events.PrivacySettings) bool { return e.CallAddChanged },
		},
		{
			name:      types.PrivacySettingTypeMessages,
			value:     types.PrivacySettingContacts,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.Messages },
			getChange: func(e events.PrivacySettings) bool { return e.MessagesChanged },
		},
		{
			name:      types.PrivacySettingTypeDefense,
			value:     types.PrivacySettingOnStandard,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.Defense },
			getChange: func(e events.PrivacySettings) bool { return e.DefenseChanged },
		},
		{
			name:      types.PrivacySettingTypeStickers,
			value:     types.PrivacySettingContactAllowlist,
			getField:  func(s types.PrivacySettings) types.PrivacySetting { return s.Stickers },
			getChange: func(e events.PrivacySettings) bool { return e.StickersChanged },
		},
	}

	for _, tc := range tests {
		var settingsOnly types.PrivacySettings
		applyPrivacySetting(&settingsOnly, nil, tc.name, tc.value)
		if got := tc.getField(settingsOnly); got != tc.value {
			t.Errorf("%s (nil evt): got %q, want %q", tc.name, got, tc.value)
		}

		var settingsWithEvt types.PrivacySettings
		var evt events.PrivacySettings
		applyPrivacySetting(&settingsWithEvt, &evt, tc.name, tc.value)
		if got := tc.getField(settingsWithEvt); got != tc.value {
			t.Errorf("%s (with evt): got %q, want %q", tc.name, got, tc.value)
		}
		if !tc.getChange(evt) {
			t.Errorf("%s (with evt): expected changed flag to be true", tc.name)
		}
	}

	var unchanged types.PrivacySettings
	var unchangedEvt events.PrivacySettings
	applyPrivacySetting(&unchanged, &unchangedEvt, types.PrivacySettingType("unknown"), types.PrivacySettingAll)
	if unchanged != (types.PrivacySettings{}) || unchangedEvt != (events.PrivacySettings{}) {
		t.Fatalf("unknown setting should not modify settings or event: %+v, %+v", unchanged, unchangedEvt)
	}
}
