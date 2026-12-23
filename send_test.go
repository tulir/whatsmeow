// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
)

func countBizNodes(nodes []waBinary.Node) int {
	count := 0
	for _, node := range nodes {
		if node.Tag == "biz" {
			count++
		}
	}
	return count
}

func TestGetMessageContentBizNode(t *testing.T) {
	list := &waE2E.Message{DocumentWithCaptionMessage: &waE2E.FutureProofMessage{
		Message: &waE2E.Message{ListMessage: &waE2E.ListMessage{
			ListType: waE2E.ListMessage_SINGLE_SELECT.Enum(),
		}},
	}}
	customBiz := []waBinary.Node{{
		Tag: "biz",
		Content: []waBinary.Node{{
			Tag:   "list",
			Attrs: waBinary.Attrs{"type": "product_list", "v": "2"},
		}},
	}}
	cli := &Client{}

	content := cli.getMessageContent(waBinary.Node{}, list, waBinary.Attrs{}, false, nodeExtraParams{})
	if count := countBizNodes(content); count != 1 {
		t.Errorf("expected 1 automatic biz node, got %d", count)
	}

	content = cli.getMessageContent(waBinary.Node{}, list, waBinary.Attrs{}, false, nodeExtraParams{additionalNodes: &customBiz})
	if count := countBizNodes(content); count != 1 {
		t.Errorf("expected only the custom biz node, got %d biz nodes", count)
	}
	if attrs := content[len(content)-1].GetChildren()[0].Attrs; attrs["type"] != "product_list" {
		t.Errorf("expected custom biz node to be kept, got %v", attrs)
	}
}
