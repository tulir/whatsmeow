// Copyright (c) 2025 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"sort"
	"sync"

	"go.mau.fi/util/exerrors"
	"go.mau.fi/util/exstrings"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

//go:embed reportingfields.json
var reportingFieldsJSON string
var getReportingFields = sync.OnceValue(func() (output []reportingField) {
	exerrors.PanicIfNotNil(json.Unmarshal(exstrings.UnsafeBytes(reportingFieldsJSON), &output))
	return
})

type reportingField struct {
	FieldNumber int              `json:"f"`
	IsMessage   bool             `json:"m,omitzero"`
	Subfields   []reportingField `json:"s,omitempty"`
}

func (cli *Client) shouldIncludeReportingToken(message *waE2E.Message) bool {
	if !cli.SendReportingTokens {
		return false
	}
	return message.ReactionMessage == nil &&
		message.EncReactionMessage == nil &&
		message.EncEventResponseMessage == nil &&
		message.PollUpdateMessage == nil
}

func (cli *Client) getMessageReportingToken(
	msgProtobuf []byte,
	msg *waE2E.Message,
	senderJID, remoteJID types.JID,
	messageID types.MessageID,
) waBinary.Node {
	reportingSecret, _ := generateMsgSecretKey(
		EncSecretReportToken, remoteJID, messageID, senderJID,
		msg.GetMessageContextInfo().GetMessageSecret(),
	)
	hasher := hmac.New(sha256.New, reportingSecret)
	hasher.Write(getReportingToken(msgProtobuf))
	return waBinary.Node{
		Tag: "reporting",
		Content: []waBinary.Node{{
			Tag:     "reporting_token",
			Attrs:   waBinary.Attrs{"v": "2"},
			Content: hasher.Sum(nil)[:16],
		}},
	}
}

func getReportingToken(messageProtobuf []byte) []byte {
	content, _ := extractReportingTokenContent(messageProtobuf, getReportingFields())
	return content
}

// Helper to find config for a field number
func getConfigForField(fields []reportingField, fieldNum int) *reportingField {
	for i := range fields {
		if fields[i].FieldNumber == fieldNum {
			return &fields[i]
		}
	}
	return nil
}

// Protobuf wire types
const (
	wireVarint = 0
	wire64bit  = 1
	wireBytes  = 2
	wire32bit  = 5
)

// extractReportingTokenContent returns false if data is malformed.
func extractReportingTokenContent(data []byte, config []reportingField) ([]byte, bool) {
	type field struct {
		Num   int
		Bytes []byte
	}
	var fields []field
	i := 0
	for i < len(data) {
		tag, tagLen := binary.Uvarint(data[i:])
		if tagLen <= 0 {
			return nil, false
		}
		rawFieldNum := tag >> 3
		if rawFieldNum == 0 || rawFieldNum > (1<<29)-1 {
			return nil, false
		}
		fieldNum := int(rawFieldNum)
		wireType := int(tag & 0x7)
		fieldCfg := getConfigForField(config, fieldNum)
		fieldStart := i
		i += tagLen
		valStart := i
		valEnd := i
		switch wireType {
		case wireVarint:
			_, n := binary.Uvarint(data[i:])
			if n <= 0 {
				return nil, false
			}
			valEnd = i + n
		case wire64bit:
			if len(data)-i < 8 {
				return nil, false
			}
			valEnd = i + 8
		case wireBytes:
			l, n := binary.Uvarint(data[i:])
			if n <= 0 || l > uint64(len(data)-i-n) {
				return nil, false
			}
			valStart = i + n
			valEnd = valStart + int(l)
		case wire32bit:
			if len(data)-i < 4 {
				return nil, false
			}
			valEnd = i + 4
		default:
			return nil, false
		}
		i = valEnd
		if fieldCfg == nil {
			continue
		}
		if wireType == wireBytes && (fieldCfg.IsMessage || len(fieldCfg.Subfields) > 0) {
			sub, ok := extractReportingTokenContent(data[valStart:valEnd], fieldCfg.Subfields)
			if !ok {
				return nil, false
			}
			if len(sub) > 0 {
				buf := make([]byte, 0, tagLen+binary.MaxVarintLen64+len(sub))
				buf = binary.AppendUvarint(buf, tag)
				buf = binary.AppendUvarint(buf, uint64(len(sub)))
				buf = append(buf, sub...)
				fields = append(fields, field{Num: fieldNum, Bytes: buf})
			}
		} else {
			fields = append(fields, field{Num: fieldNum, Bytes: data[fieldStart:valEnd]})
		}
	}
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Num < fields[j].Num })
	var out []byte
	for _, f := range fields {
		out = append(out, f.Bytes...)
	}
	return out, true
}
