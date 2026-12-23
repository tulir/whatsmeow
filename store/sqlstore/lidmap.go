// Copyright (c) 2025 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

// Package sqlstore contains an SQL-backed implementation of the interfaces in the store package.
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/rs/zerolog"
	"go.mau.fi/util/dbutil"
	"go.mau.fi/util/exslices"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

type CachedLIDMap struct {
	db *dbutil.Database

	pnToLIDCache map[string]string
	lidToPNCache map[string]string
	cacheFilled  bool
	// Lock order: lidWriteLock -> lidCacheLock (never the other way around).
	//
	// lidCacheLock protects the cache fields. Cache hits only take its read lock, so they
	// never wait for a database write.
	lidCacheLock sync.RWMutex
	// lidWriteLock serializes everything that changes the cache (writers, FillCache and
	// cache-miss lookups), so DB writes and cache updates stay ordered without holding
	// lidCacheLock during database writes. A cache-miss lookup can't run between a writer's
	// commit and its cache update, so it can safely populate the cache.
	lidWriteLock sync.Mutex
}

var _ store.LIDStore = (*CachedLIDMap)(nil)

func NewCachedLIDMap(db *dbutil.Database) *CachedLIDMap {
	return &CachedLIDMap{
		db: db,

		pnToLIDCache: make(map[string]string),
		lidToPNCache: make(map[string]string),
	}
}

const (
	deleteExistingLIDMappingQuery = `DELETE FROM whatsmeow_lid_map WHERE (lid<>$1 AND pn=$2)`
	putLIDMappingQuery            = `
		INSERT INTO whatsmeow_lid_map (lid, pn)
		VALUES ($1, $2)
		ON CONFLICT (lid) DO UPDATE SET pn=excluded.pn WHERE whatsmeow_lid_map.pn<>excluded.pn
	`
	getLIDForPNQuery       = `SELECT lid FROM whatsmeow_lid_map WHERE pn=$1`
	getPNForLIDQuery       = `SELECT pn FROM whatsmeow_lid_map WHERE lid=$1`
	getAllLIDMappingsQuery = `SELECT lid, pn FROM whatsmeow_lid_map`
)

var convertLIDRow = dbutil.ConvertRowFn[store.LIDMapping](func(rows dbutil.Scannable) (store.LIDMapping, error) {
	var lidUser, pnUser string
	err := rows.Scan(&lidUser, &pnUser)
	if err != nil {
		return store.LIDMapping{}, err
	}
	return store.LIDMapping{
		LID: types.JID{User: lidUser, Server: types.DefaultUserServer},
		PN:  types.JID{User: pnUser, Server: types.DefaultUserServer},
	}, nil
})

func (s *CachedLIDMap) FillCache(ctx context.Context) error {
	s.lidWriteLock.Lock()
	defer s.lidWriteLock.Unlock()
	s.lidCacheLock.Lock()
	defer s.lidCacheLock.Unlock()
	res := convertLIDRow.NewRowIter(s.db.Query(ctx, getAllLIDMappingsQuery))
	err := s.scanManyLids(res, nil)
	s.cacheFilled = err == nil
	return err
}

func (s *CachedLIDMap) scanManyLids(res dbutil.RowIter[store.LIDMapping], fn func(lid, pn string)) error {
	return res.Iter(func(mapping store.LIDMapping) (bool, error) {
		s.pnToLIDCache[mapping.PN.User] = mapping.LID.User
		s.lidToPNCache[mapping.LID.User] = mapping.PN.User
		if fn != nil {
			fn(mapping.LID.User, mapping.PN.User)
		}
		return true, nil
	})
}

func (s *CachedLIDMap) getLIDMapping(ctx context.Context, source types.JID, targetServer, query string, sourceToTarget, targetToSource map[string]string) (types.JID, error) {
	s.lidCacheLock.RLock()
	targetUser, ok := sourceToTarget[source.User]
	cacheFilled := s.cacheFilled
	s.lidCacheLock.RUnlock()
	if ok || cacheFilled {
		if targetUser == "" {
			return types.JID{}, nil
		}
		return types.JID{User: targetUser, Device: source.Device, Server: targetServer}, nil
	}
	s.lidWriteLock.Lock()
	defer s.lidWriteLock.Unlock()
	err := s.db.QueryRow(ctx, query, source.User).Scan(&targetUser)
	if errors.Is(err, sql.ErrNoRows) {
		// continue with empty result
	} else if err != nil {
		return types.JID{}, err
	}
	s.lidCacheLock.Lock()
	defer s.lidCacheLock.Unlock()
	sourceToTarget[source.User] = targetUser
	if targetUser != "" {
		targetToSource[targetUser] = source.User
		return types.JID{User: targetUser, Device: source.Device, Server: targetServer}, nil
	}
	return types.JID{}, nil
}

func (s *CachedLIDMap) GetLIDForPN(ctx context.Context, pn types.JID) (types.JID, error) {
	if pn.Server != types.DefaultUserServer {
		return types.JID{}, fmt.Errorf("invalid GetLIDForPN call with non-PN JID %s", pn)
	}
	return s.getLIDMapping(
		ctx, pn, types.HiddenUserServer, getLIDForPNQuery,
		s.pnToLIDCache, s.lidToPNCache,
	)
}

func (s *CachedLIDMap) GetPNForLID(ctx context.Context, lid types.JID) (types.JID, error) {
	if lid.Server != types.HiddenUserServer {
		return types.JID{}, fmt.Errorf("invalid GetPNForLID call with non-LID JID %s", lid)
	}
	return s.getLIDMapping(
		ctx, lid, types.DefaultUserServer, getPNForLIDQuery,
		s.lidToPNCache, s.pnToLIDCache,
	)
}

func (s *CachedLIDMap) GetManyLIDsForPNs(ctx context.Context, pns []types.JID) (map[types.JID]types.JID, error) {
	if len(pns) == 0 {
		return nil, nil
	}

	result := make(map[types.JID]types.JID, len(pns))

	s.lidCacheLock.RLock()
	missingPNs := make([]string, 0, len(pns))
	missingPNDevices := make(map[string][]types.JID)
	for _, pn := range pns {
		if pn.Server != types.DefaultUserServer {
			continue
		}
		if lidUser, ok := s.pnToLIDCache[pn.User]; ok && lidUser != "" {
			result[pn] = types.JID{User: lidUser, Device: pn.Device, Server: types.HiddenUserServer}
		} else if !s.cacheFilled {
			missingPNs = append(missingPNs, pn.User)
			missingPNDevices[pn.User] = append(missingPNDevices[pn.User], pn)
		}
	}
	s.lidCacheLock.RUnlock()

	if len(missingPNs) == 0 {
		return result, nil
	}

	s.lidWriteLock.Lock()
	defer s.lidWriteLock.Unlock()

	var res dbutil.RowIter[store.LIDMapping]
	if s.db.Dialect == dbutil.Postgres && PostgresArrayWrapper != nil {
		res = convertLIDRow.NewRowIter(s.db.Query(
			ctx,
			`SELECT lid, pn FROM whatsmeow_lid_map WHERE pn = ANY($1)`,
			PostgresArrayWrapper(missingPNs),
		))
	} else {
		placeholders := make([]string, len(missingPNs))
		for i := range missingPNs {
			placeholders[i] = fmt.Sprintf("$%d", i+1)
		}
		res = convertLIDRow.NewRowIter(s.db.Query(
			ctx,
			fmt.Sprintf(`SELECT lid, pn FROM whatsmeow_lid_map WHERE pn IN (%s)`, strings.Join(placeholders, ",")),
			exslices.CastToAny(missingPNs)...,
		))
	}
	s.lidCacheLock.Lock()
	defer s.lidCacheLock.Unlock()
	err := s.scanManyLids(res, func(lid, pn string) {
		for _, dev := range missingPNDevices[pn] {
			lidDev := dev
			lidDev.Server = types.HiddenUserServer
			lidDev.User = lid
			result[dev] = lidDev
		}
	})
	return result, err
}

func (s *CachedLIDMap) isCached(lid, pn types.JID) bool {
	s.lidCacheLock.RLock()
	defer s.lidCacheLock.RUnlock()
	cachedLID, ok := s.pnToLIDCache[pn.User]
	return ok && cachedLID == lid.User
}

// writeAndUpdateCache runs the DB write without holding lidCacheLock, then applies the
// cache update only if the write succeeded. The caller must hold lidWriteLock.
func (s *CachedLIDMap) writeAndUpdateCache(ctx context.Context, write func(ctx context.Context) error, update func()) error {
	err := s.db.DoTxn(ctx, nil, write)
	if err != nil {
		return err
	}
	s.lidCacheLock.Lock()
	defer s.lidCacheLock.Unlock()
	update()
	return nil
}

func (s *CachedLIDMap) PutLIDMapping(ctx context.Context, lid, pn types.JID) error {
	if lid.Server != types.HiddenUserServer || pn.Server != types.DefaultUserServer {
		return fmt.Errorf("invalid PutLIDMapping call %s/%s", lid, pn)
	}
	// Fast path so redundant puts don't wait behind a slow write
	if s.isCached(lid, pn) {
		return nil
	}
	s.lidWriteLock.Lock()
	defer s.lidWriteLock.Unlock()
	if s.isCached(lid, pn) {
		return nil
	}
	return s.writeAndUpdateCache(ctx, func(ctx context.Context) error {
		return s.putLIDMappingDB(ctx, lid, pn)
	}, func() {
		s.updateCacheUnlocked(lid, pn)
	})
}

func (s *CachedLIDMap) filterCachedMappings(mappings []store.LIDMapping) []store.LIDMapping {
	s.lidCacheLock.RLock()
	defer s.lidCacheLock.RUnlock()
	return slices.DeleteFunc(mappings, func(mapping store.LIDMapping) bool {
		cachedLID, ok := s.pnToLIDCache[mapping.PN.User]
		return ok && cachedLID == mapping.LID.User
	})
}

func (s *CachedLIDMap) allCached(mappings []store.LIDMapping) bool {
	s.lidCacheLock.RLock()
	defer s.lidCacheLock.RUnlock()
	for _, mapping := range mappings {
		if cachedLID, ok := s.pnToLIDCache[mapping.PN.User]; !ok || cachedLID != mapping.LID.User {
			return false
		}
	}
	return true
}

func (s *CachedLIDMap) PutManyLIDMappings(ctx context.Context, mappings []store.LIDMapping) error {
	mappings = slices.DeleteFunc(mappings, func(mapping store.LIDMapping) bool {
		if mapping.LID.Server != types.HiddenUserServer || mapping.PN.Server != types.DefaultUserServer {
			zerolog.Ctx(ctx).Debug().
				Stringer("entry_lid", mapping.LID).
				Stringer("entry_pn", mapping.PN).
				Msg("Ignoring invalid entry in PutManyLIDMappings")
			return true
		}
		return false
	})
	// Fast path so redundant puts don't wait behind a slow write
	if s.allCached(mappings) {
		return nil
	}
	s.lidWriteLock.Lock()
	defer s.lidWriteLock.Unlock()
	mappings = s.filterCachedMappings(mappings)
	mappings = exslices.DeduplicateUnsortedOverwrite(mappings)
	if len(mappings) == 0 {
		return nil
	}
	return s.writeAndUpdateCache(ctx, func(ctx context.Context) error {
		for _, mapping := range mappings {
			err := s.putLIDMappingDB(ctx, mapping.LID, mapping.PN)
			if err != nil {
				return err
			}
		}
		return nil
	}, func() {
		for _, mapping := range mappings {
			s.updateCacheUnlocked(mapping.LID, mapping.PN)
		}
	})
}

func (s *CachedLIDMap) putLIDMappingDB(ctx context.Context, lid, pn types.JID) error {
	if lid.Server != types.HiddenUserServer || pn.Server != types.DefaultUserServer {
		return fmt.Errorf("invalid PutLIDMapping call %s/%s", lid, pn)
	}
	_, err := s.db.Exec(ctx, deleteExistingLIDMappingQuery, lid.User, pn.User)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, putLIDMappingQuery, lid.User, pn.User)
	return err
}

func (s *CachedLIDMap) updateCacheUnlocked(lid, pn types.JID) {
	oldLID := s.pnToLIDCache[pn.User]
	oldPN := s.lidToPNCache[lid.User]
	s.pnToLIDCache[pn.User] = lid.User
	s.lidToPNCache[lid.User] = pn.User
	if oldPN != "" && oldPN != pn.User && s.pnToLIDCache[oldPN] == lid.User {
		delete(s.pnToLIDCache, oldPN)
	}
	if oldLID != "" && oldLID != lid.User && s.lidToPNCache[oldLID] == pn.User {
		delete(s.lidToPNCache, oldLID)
	}
}
