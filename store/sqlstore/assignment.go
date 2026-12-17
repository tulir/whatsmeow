// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package sqlstore

import (
	"context"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

var _ store.AssignmentStore = (*SQLStore)(nil)

func (s *SQLStore) LoadAssignments(ctx context.Context) (map[string]types.DeviceAgent, map[types.JID]store.Assignment, error) {
	agents := make(map[string]types.DeviceAgent)
	chats := make(map[types.JID]store.Assignment)
	rows, err := s.db.Query(ctx, "SELECT agent_id, name, device_id, deleted FROM whatsmeow_device_agent WHERE our_jid=$1", s.JID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a types.DeviceAgent
		if err = rows.Scan(&a.ID, &a.Name, &a.DeviceID, &a.Deleted); err != nil {
			return nil, nil, err
		}
		agents[a.ID] = a
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = s.db.Query(ctx, "SELECT chat_jid, agent_id, write_order FROM whatsmeow_chat_assignment WHERE our_jid=$1", s.JID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var jid types.JID
		var id store.Assignment
		if err = rows.Scan(&jid, &id.AgentID, &id.Order); err != nil {
			return nil, nil, err
		}
		chats[jid] = id
	}
	return agents, chats, rows.Err()
}

func (s *SQLStore) SaveAgent(ctx context.Context, a types.DeviceAgent, remove bool) error {
	if remove {
		_, err := s.db.Exec(ctx, "DELETE FROM whatsmeow_device_agent WHERE our_jid=$1 AND agent_id=$2", s.JID, a.ID)
		return err
	}
	_, err := s.db.Exec(ctx, `INSERT INTO whatsmeow_device_agent (our_jid,agent_id,name,device_id,deleted) VALUES ($1,$2,$3,$4,$5)
 ON CONFLICT (our_jid,agent_id) DO UPDATE SET name=excluded.name,device_id=excluded.device_id,deleted=excluded.deleted`, s.JID, a.ID, a.Name, a.DeviceID, a.Deleted)
	return err
}

func (s *SQLStore) SaveAssignment(ctx context.Context, chat, alt types.JID, id store.Assignment) error {
	return s.db.DoTxn(ctx, nil, func(ctx context.Context) error {
		if _, err := s.db.Exec(ctx, "DELETE FROM whatsmeow_chat_assignment WHERE our_jid=$1 AND chat_jid IN ($2,$3)", s.JID, chat, alt.String()); err != nil || (id.AgentID == "" && !alt.IsEmpty()) {
			return err
		}
		_, err := s.db.Exec(ctx, "INSERT INTO whatsmeow_chat_assignment (our_jid,chat_jid,agent_id,write_order) VALUES ($1,$2,$3,$4)", s.JID, chat, id.AgentID, id.Order)
		return err
	})
}

func (s *SQLStore) ResetAssignments(ctx context.Context) error {
	return s.db.DoTxn(ctx, nil, func(ctx context.Context) error {
		if _, err := s.db.Exec(ctx, "DELETE FROM whatsmeow_chat_assignment WHERE our_jid=$1", s.JID); err != nil {
			return err
		}
		_, err := s.db.Exec(ctx, "DELETE FROM whatsmeow_device_agent WHERE our_jid=$1", s.JID)
		return err
	})
}
