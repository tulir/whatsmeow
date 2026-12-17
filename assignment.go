// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waServerSync"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

type assignmentState struct {
	sync.Mutex
	agents map[string]types.DeviceAgent
	chats  map[types.JID]store.Assignment
	order  int64
}

func (cli *Client) loadAssignments(ctx context.Context) error {
	s := &cli.assignments
	if s.agents != nil {
		return nil
	}
	if db, ok := cli.Store.AppState.(store.AssignmentStore); ok {
		agents, chats, err := db.LoadAssignments(ctx)
		if err != nil {
			return err
		}
		s.agents, s.chats = agents, chats
		for _, entry := range chats {
			s.order = max(s.order, entry.Order)
		}
	}
	if s.agents == nil {
		s.agents = make(map[string]types.DeviceAgent)
	}
	if s.chats == nil {
		s.chats = make(map[types.JID]store.Assignment)
	}
	return nil
}

// resetAssignments runs after a replacement snapshot is committed, so a store
// failure is logged instead of discarding the rest of the snapshot.
func (cli *Client) resetAssignments(ctx context.Context) {
	s := &cli.assignments
	s.Lock()
	defer s.Unlock()
	if db, ok := cli.Store.AppState.(store.AssignmentStore); ok {
		if err := db.ResetAssignments(ctx); err != nil {
			cli.Log.Errorf("Failed to reset chat assignments: %v", err)
		}
	}
	s.agents = make(map[string]types.DeviceAgent)
	s.chats = make(map[types.JID]store.Assignment)
}

func (cli *Client) formatAgent(a types.DeviceAgent) types.DeviceAgent {
	a.IsMe = cli.Store.ID != nil && int32(cli.Store.GetJID().Device) == a.DeviceID
	if a.DeviceID == 0 {
		if cli.Store.BusinessName != "" {
			a.Name = cli.Store.BusinessName
		} else if cli.Store.PushName != "" {
			a.Name = cli.Store.PushName
		}
	}
	return a
}

// GetAgents lists synced WhatsApp Business agents, including soft-deleted agents.
func (cli *Client) GetAgents(ctx context.Context) ([]types.DeviceAgent, error) {
	s := &cli.assignments
	s.Lock()
	defer s.Unlock()
	if err := cli.loadAssignments(ctx); err != nil {
		return nil, err
	}
	out := make([]types.DeviceAgent, 0, len(s.agents))
	for _, id := range slices.Sorted(maps.Keys(s.agents)) {
		out = append(out, cli.formatAgent(s.agents[id]))
	}
	return out, nil
}

func (cli *Client) assignmentAlternate(ctx context.Context, chat types.JID) (types.JID, error) {
	if cli.Store.LIDs == nil {
		return types.EmptyJID, nil
	}
	alt, err := cli.Store.GetAltJID(ctx, chat.ToNonAD())
	return alt.ToNonAD(), err
}

// GetChatAgent returns nil for an unassigned chat or an agent still awaiting sync.
func (cli *Client) GetChatAgent(ctx context.Context, chat types.JID) (*types.DeviceAgent, error) {
	chat = chat.ToNonAD()
	s := &cli.assignments
	s.Lock()
	defer s.Unlock()
	if err := cli.loadAssignments(ctx); err != nil {
		return nil, err
	}
	alt, err := cli.assignmentAlternate(ctx, chat)
	if err != nil {
		return nil, err
	}
	entry := s.chats[chat]
	if s.chats[alt].Order > entry.Order {
		entry = s.chats[alt]
	}
	a, ok := s.agents[entry.AgentID]
	if !ok {
		return nil, nil
	}
	a = cli.formatAgent(a)
	return &a, nil
}

// GetAssignedChats lists chats synced for the given agent.
func (cli *Client) GetAssignedChats(ctx context.Context, id string) ([]types.JID, error) {
	s := &cli.assignments
	s.Lock()
	defer s.Unlock()
	if err := cli.loadAssignments(ctx); err != nil {
		return nil, err
	}
	out := []types.JID{}
	if _, ok := s.agents[id]; ok {
		for chat, agent := range s.chats {
			if agent.AgentID != id {
				continue
			}
			alt, err := cli.assignmentAlternate(ctx, chat)
			if err != nil {
				return nil, err
			}
			if agent.Order >= s.chats[alt].Order {
				out = append(out, chat)
			}
		}
	}
	slices.SortFunc(out, func(a, b types.JID) int { return strings.Compare(a.String(), b.String()) })
	return out, nil
}

// AssignChat sets the business agent for a chat. Pass the chat's LID when available.
func (cli *Client) AssignChat(ctx context.Context, chat types.JID, id string) error {
	if id == "" {
		return errors.New("empty agent ID")
	}
	return cli.SendAppState(ctx, appstate.BuildChatAssignment(chat, id))
}

// UnassignChat clears the business agent using a SET with an explicit empty ID.
func (cli *Client) UnassignChat(ctx context.Context, chat types.JID) error {
	return cli.SendAppState(ctx, appstate.BuildChatAssignment(chat, ""))
}

// applyAssignment only fails when the stored state can't be loaded. The mutation
// is already committed, so lookup and save failures are logged.
func (cli *Client) applyAssignment(ctx context.Context, m appstate.Mutation, full bool) ([]any, error) {
	if len(m.Index) != 2 || m.Index[1] == "" {
		return nil, nil
	}
	key := m.Index[1]
	ts := time.UnixMilli(m.Action.GetTimestamp())
	s := &cli.assignments
	s.Lock()
	defer s.Unlock()
	if err := cli.loadAssignments(ctx); err != nil {
		return nil, err
	}
	db, _ := cli.Store.AppState.(store.AssignmentStore)
	if m.Index[0] == appstate.IndexDeviceAgent {
		old, known := s.agents[key]
		remove := m.Operation == waServerSync.SyncdMutation_REMOVE
		a := types.DeviceAgent{ID: key, DeviceID: -1}
		if remove {
			if known {
				a = old
			}
		} else {
			act := m.Action.GetAgentAction()
			if m.Operation != waServerSync.SyncdMutation_SET || act == nil {
				return nil, nil
			}
			a.Name, a.Deleted = act.GetName(), act.GetIsDeleted()
			if act.DeviceID != nil {
				a.DeviceID = act.GetDeviceID()
			}
		}
		if db != nil {
			if err := db.SaveAgent(ctx, a, remove); err != nil {
				cli.Log.Errorf("Failed to save business agent: %v", err)
			}
		}
		out := []any{&events.DeviceAgent{Agent: cli.formatAgent(a), Removed: remove, Timestamp: ts, FromFullSync: full}}
		if remove {
			delete(s.agents, key)
		} else {
			s.agents[key] = a
			if !known {
				for chat, id := range s.chats {
					if id.AgentID == key {
						alt, _ := cli.assignmentAlternate(ctx, chat)
						if s.chats[alt].Order > id.Order {
							continue
						}
						out = append(out, &events.ChatAssignment{JID: chat, AgentID: key, Timestamp: ts, FromFullSync: full})
					}
				}
			}
		}
		return out, nil
	}
	act := m.Action.GetChatAssignment()
	if m.Operation != waServerSync.SyncdMutation_SET || act == nil {
		return nil, nil
	}
	chat, err := types.ParseJID(key)
	if err != nil || chat.User == "" || chat.Server == "" || strings.Count(key, "@") != 1 {
		return nil, nil
	}
	chat = chat.ToNonAD()
	alt, err := cli.assignmentAlternate(ctx, chat)
	if err != nil {
		// Order resolves the latest entry once the addresses can be linked.
		cli.Log.Warnf("Failed to look up the other address of an assigned chat: %v", err)
		alt = types.EmptyJID
	}
	id := act.GetDeviceAgentID()
	entry := store.Assignment{AgentID: id, Order: s.order + 1}
	if db != nil {
		if err = db.SaveAssignment(ctx, chat, alt, entry); err != nil {
			cli.Log.Errorf("Failed to save chat assignment: %v", err)
		}
	}
	s.order = entry.Order
	delete(s.chats, alt)
	if id == "" && !alt.IsEmpty() {
		delete(s.chats, chat)
	} else {
		s.chats[chat] = entry
	}
	if _, ok := s.agents[id]; id != "" && !ok {
		return nil, nil
	}
	return []any{&events.ChatAssignment{JID: chat, AgentID: id, Timestamp: ts, FromFullSync: full}}, nil
}

type assignmentSnapshot struct {
	agents map[string]types.DeviceAgent
	chats  map[types.JID]store.Assignment
}

func (cli *Client) beforeReplacement(ctx context.Context) (*assignmentSnapshot, error) {
	s := &cli.assignments
	s.Lock()
	defer s.Unlock()
	if err := cli.loadAssignments(ctx); err != nil {
		return nil, err
	}
	// resetAssignments detaches these maps before any replacement mutation.
	return &assignmentSnapshot{s.agents, s.chats}, nil
}

func (cli *Client) missingAssignments(ctx context.Context, old *assignmentSnapshot, updates []any) []any {
	if old == nil {
		return updates
	}
	s := &cli.assignments
	s.Lock()
	defer s.Unlock()
	seen := make(map[types.JID]bool)
	agents := make(map[string]bool)
	for _, update := range updates {
		switch evt := update.(type) {
		case *events.DeviceAgent:
			agents[evt.Agent.ID] = true
		case *events.ChatAssignment:
			seen[evt.JID] = true
		}
	}
	now := time.Now()
	for jid, entry := range old.chats {
		if entry.AgentID == "" || seen[jid] || s.chats[jid].AgentID != "" {
			continue
		}
		// A failed lookup cannot suppress an already committed removal.
		alt, _ := cli.assignmentAlternate(ctx, jid)
		if old.chats[alt].Order > entry.Order || seen[alt] || s.chats[alt].AgentID != "" {
			continue
		}
		updates = append(updates, &events.ChatAssignment{JID: jid, Timestamp: now, FromFullSync: true})
	}
	for id, a := range old.agents {
		if _, exists := s.agents[id]; !exists && !agents[id] {
			updates = append(updates, &events.DeviceAgent{Agent: cli.formatAgent(a), Removed: true, Timestamp: now, FromFullSync: true})
		}
	}
	return updates
}
