// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"slices"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

func TestParseBotProfilesFull(t *testing.T) {
	botJID := types.NewJID("13135550002", types.DefaultUserServer)
	list := &waBinary.Node{
		Tag: "list",
		Content: []waBinary.Node{{
			Tag:   "user",
			Attrs: waBinary.Attrs{"jid": botJID},
			Content: []waBinary.Node{{
				Tag: "bot",
				Content: []waBinary.Node{{
					Tag:   "profile",
					Attrs: waBinary.Attrs{"persona_id": "persona-1"},
					Content: []waBinary.Node{
						{Tag: "name", Content: []byte("Test Bot")},
						{Tag: "attributes", Content: []byte("attr1")},
						{Tag: "description", Content: []byte("A helpful bot")},
						{Tag: "category", Content: []byte("Assistant")},
						{Tag: "default"},
						{
							Tag: "commands",
							Content: []waBinary.Node{
								{Tag: "description", Content: []byte("Available commands")},
								{
									Tag: "command",
									Content: []waBinary.Node{
										{Tag: "name", Content: []byte("imagine")},
										{Tag: "description", Content: []byte("Generate an image")},
									},
								},
							},
						},
						{
							Tag: "prompts",
							Content: []waBinary.Node{
								{
									Tag: "prompt",
									Content: []waBinary.Node{
										{Tag: "emoji", Content: []byte("👋")},
										{Tag: "text", Content: []byte("Say hello")},
									},
								},
							},
						},
					},
				}},
			}},
		}},
	}

	profiles := parseBotProfiles(list)
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profiles))
	}
	got := profiles[0]
	if got.JID != botJID {
		t.Errorf("JID = %v, want %v", got.JID, botJID)
	}
	if got.Name != "Test Bot" {
		t.Errorf("Name = %q, want %q", got.Name, "Test Bot")
	}
	if got.Attributes != "attr1" {
		t.Errorf("Attributes = %q, want %q", got.Attributes, "attr1")
	}
	if got.Description != "A helpful bot" {
		t.Errorf("Description = %q, want %q", got.Description, "A helpful bot")
	}
	if got.Category != "Assistant" {
		t.Errorf("Category = %q, want %q", got.Category, "Assistant")
	}
	if !got.IsDefault {
		t.Errorf("IsDefault = false, want true")
	}
	if got.PersonaID != "persona-1" {
		t.Errorf("PersonaID = %q, want %q", got.PersonaID, "persona-1")
	}
	if got.CommandsDescription != "Available commands" {
		t.Errorf("CommandsDescription = %q, want %q", got.CommandsDescription, "Available commands")
	}
	wantCommands := []types.BotProfileCommand{{Name: "imagine", Description: "Generate an image"}}
	if !slices.Equal(got.Commands, wantCommands) {
		t.Errorf("Commands = %+v, want %+v", got.Commands, wantCommands)
	}
	wantPrompts := []string{"👋 Say hello"}
	if !slices.Equal(got.Prompts, wantPrompts) {
		t.Errorf("Prompts = %+v, want %+v", got.Prompts, wantPrompts)
	}
}

func TestParseBotProfilesMissingOptionalFields(t *testing.T) {
	botJID := types.NewJID("13135550002", types.DefaultUserServer)
	list := &waBinary.Node{
		Tag: "list",
		Content: []waBinary.Node{{
			Tag:   "user",
			Attrs: waBinary.Attrs{"jid": botJID},
			Content: []waBinary.Node{{
				Tag: "bot",
				Content: []waBinary.Node{{
					Tag: "profile",
					Content: []waBinary.Node{
						{Tag: "name", Content: []byte("Minimal Bot")},
						{
							Tag: "commands",
							Content: []waBinary.Node{
								{
									Tag: "command",
									Content: []waBinary.Node{
										{Tag: "name", Content: []byte("help")},
									},
								},
							},
						},
						{
							Tag: "prompts",
							Content: []waBinary.Node{
								{
									Tag: "prompt",
									Content: []waBinary.Node{
										{Tag: "text", Content: []byte("Ask anything")},
									},
								},
								{
									Tag: "prompt",
									Content: []waBinary.Node{
										{Tag: "emoji", Content: []byte("✨")},
									},
								},
								{
									Tag: "prompt",
								},
							},
						},
					},
				}},
			}},
		}},
	}

	profiles := parseBotProfiles(list)
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profiles))
	}
	got := profiles[0]
	if got.Name != "Minimal Bot" {
		t.Errorf("Name = %q, want %q", got.Name, "Minimal Bot")
	}
	if got.Attributes != "" || got.Description != "" || got.Category != "" || got.CommandsDescription != "" {
		t.Errorf("expected empty optional fields, got %+v", got)
	}
	wantCommands := []types.BotProfileCommand{{Name: "help", Description: ""}}
	if !slices.Equal(got.Commands, wantCommands) {
		t.Errorf("Commands = %+v, want %+v", got.Commands, wantCommands)
	}
	wantPrompts := []string{"Ask anything", "✨"}
	if !slices.Equal(got.Prompts, wantPrompts) {
		t.Errorf("Prompts = %+v, want %+v", got.Prompts, wantPrompts)
	}
}

func TestParseBotProfilesSkipsInvalidAndMissingProfileNodes(t *testing.T) {
	validJID := types.NewJID("13135550002", types.DefaultUserServer)
	errorJID := types.NewJID("13135550003", types.DefaultUserServer)
	list := &waBinary.Node{
		Tag: "list",
		Content: []waBinary.Node{
			{Tag: "other", Attrs: waBinary.Attrs{"jid": validJID}},
			{Tag: "user"},
			{
				Tag:   "user",
				Attrs: waBinary.Attrs{"jid": errorJID},
				Content: []waBinary.Node{{
					Tag:     "bot",
					Content: []waBinary.Node{{Tag: "error", Attrs: waBinary.Attrs{"code": "404"}}},
				}},
			},
			{
				Tag:   "user",
				Attrs: waBinary.Attrs{"jid": validJID},
				Content: []waBinary.Node{{
					Tag: "bot",
					Content: []waBinary.Node{{
						Tag: "profile",
						Content: []waBinary.Node{
							{Tag: "name", Content: []waBinary.Node{{Tag: "unexpected"}}},
						},
					}},
				}},
			},
		},
	}

	profiles := parseBotProfiles(list)
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profiles))
	}
	if profiles[0].JID != validJID || profiles[0].Name != "" {
		t.Errorf("unexpected profile: %+v", profiles[0])
	}

	if got := parseBotProfiles(nil); len(got) != 0 {
		t.Errorf("expected empty result for nil list, got %+v", got)
	}
}

func TestParseBotProfilesWithoutCommandsDoesNotLeakProfileDescription(t *testing.T) {
	botJID := types.NewJID("13135550002", types.DefaultUserServer)
	list := &waBinary.Node{
		Tag: "list",
		Content: []waBinary.Node{{
			Tag:   "user",
			Attrs: waBinary.Attrs{"jid": botJID},
			Content: []waBinary.Node{{
				Tag: "bot",
				Content: []waBinary.Node{{
					Tag: "profile",
					Content: []waBinary.Node{
						{Tag: "name", Content: []byte("No Commands Bot")},
						{Tag: "description", Content: []byte("Profile bio")},
					},
				}},
			}},
		}},
	}

	profiles := parseBotProfiles(list)
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profiles))
	}
	if profiles[0].Description != "Profile bio" {
		t.Errorf("Description = %q, want %q", profiles[0].Description, "Profile bio")
	}
	if profiles[0].CommandsDescription != "" {
		t.Errorf("CommandsDescription = %q, want empty", profiles[0].CommandsDescription)
	}
	if len(profiles[0].Commands) != 0 {
		t.Errorf("Commands = %+v, want empty", profiles[0].Commands)
	}
}
