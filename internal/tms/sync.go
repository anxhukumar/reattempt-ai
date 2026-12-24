package tms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/store"
	"github.com/anxhukumar/reattempt-ai/internal/store/db"
	"github.com/jackc/pgx/v5"
)

const (
	defaultPerPage      = 50
	defaultPollInterval = 60 * time.Second // 1–2 RPM steady state, leaving ~26 RPM free for writes
)

// Syncer handles idempotent NDR ingestion, startup backfill, and backup polling.
type Syncer struct {
	client TransportClient
	store  *store.Store
	logger *slog.Logger
}

// NewSyncer creates a new NDR ingestion and sync service.
func NewSyncer(client TransportClient, st *store.Store, logger *slog.Logger) *Syncer {
	return &Syncer{
		client: client,
		store:  st,
		logger: logger.With("component", "tms_sync"),
	}
}

// IngestNDR saves a single NDR event inside a transaction.
// Returns isNew=true only if this ndr_id has never been ingested before.
func (s *Syncer) IngestNDR(ctx context.Context, evt NDREvent, source string) (bool, error) {
	if evt.NDRID == "" || evt.AWB == "" {
		return false, fmt.Errorf("missing required ndr_id or awb")
	}

	itemsJSON, err := json.Marshal(evt.Items)
	if err != nil {
		return false, fmt.Errorf("marshal items: %w", err)
	}
	rawPayload, err := json.Marshal(evt)
	if err != nil {
		return false, fmt.Errorf("marshal raw ndr payload: %w", err)
	}

	attemptNo := evt.AttemptNo
	if attemptNo <= 0 {
		attemptNo = 1
	}
	attemptedAt := evt.AttemptedAt
	if attemptedAt.IsZero() {
		attemptedAt = time.Now().UTC()
	}

	var isNew bool

	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		// 1. Upsert canonical shipment record keyed by AWB.
		_, err := q.UpsertShipmentFromNDR(ctx, db.UpsertShipmentFromNDRParams{
			Awb:               evt.AWB,
			LatestNdrID:       evt.NDRID,
			Brand:             evt.Brand,
			ReasonCode:        evt.ReasonCode,
			CourierRemark:     evt.CourierRemark,
			AttemptNo:         attemptNo,
			AttemptedAt:       store.ToPgTimestamptz(attemptedAt),
			PaymentMode:       evt.PaymentMode,
			CodAmount:         evt.CODAmount,
			CustomerName:      evt.Customer.Name,
			CustomerPhone:     evt.Customer.Phone,
			PreferredLanguage: store.ToPgText(evt.Customer.PreferredLanguage),
			AddressLine1:      evt.Address.Line1,
			AddressCity:       evt.Address.City,
			AddressPincode:    evt.Address.Pincode,
			Items:             itemsJSON,
		})
		if err != nil {
			return fmt.Errorf("upsert shipment %s: %w", evt.AWB, err)
		}

		// 2. Deduplicate event by ndr_id.
		_, err = q.InsertNDREventIfNew(ctx, db.InsertNDREventIfNewParams{
			NdrID:         evt.NDRID,
			Awb:           evt.AWB,
			ReasonCode:    evt.ReasonCode,
			CourierRemark: evt.CourierRemark,
			AttemptNo:     attemptNo,
			AttemptedAt:   store.ToPgTimestamptz(attemptedAt),
			Source:        source,
			RawPayload:    rawPayload,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			isNew = false
			return nil
		}
		if err != nil {
			return fmt.Errorf("insert ndr event %s: %w", evt.NDRID, err)
		}

		isNew = true

		// 3. Record audit timeline entry only on first-time ingestion (no PII in summary/metadata).
		meta, _ := json.Marshal(map[string]any{
			"ndr_id":      evt.NDRID,
			"reason_code": evt.ReasonCode,
			"attempt_no":  attemptNo,
			"source":      source,
		})
		err = q.InsertTimelineEvent(ctx, db.InsertTimelineEventParams{
			Awb:       evt.AWB,
			EventType: "ndr.ingested",
			Actor:     "system",
			Summary:   fmt.Sprintf("NDR %s received via %s (%s)", evt.NDRID, source, evt.ReasonCode),
			Metadata:  meta,
		})
		if err != nil {
			return fmt.Errorf("insert timeline event: %w", err)
		}

		return nil
	})

	if err != nil {
		return false, err
	}
	return isNew, nil
}

// BackfillOpenNDRs walks all pages of GET /v1/ndr?status=open at PriorityLow.
func (s *Syncer) BackfillOpenNDRs(ctx context.Context) error {
	s.logger.Info("starting initial open NDR backfill")
	totalSeen, totalNew, err := s.pullOpenPages(ctx, "backfill", false)
	if err != nil {
		return err
	}
	s.logger.Info("initial backfill complete", "seen", totalSeen, "new_inserted", totalNew)
	return nil
}

// StartBackgroundSync runs startup backfill once, then polls periodically as webhook backup.
func (s *Syncer) StartBackgroundSync(ctx context.Context, pollInterval time.Duration) {
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}

	if err := s.BackfillOpenNDRs(ctx); err != nil && !errors.Is(err, context.Canceled) {
		s.logger.Error("initial backfill failed; backup poller will keep retrying", "err", err)
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("stopping background TMS poller")
			return
		case <-ticker.C:
			// stopOnAllKnown=true keeps steady-state polling to ~1 request/min when webhooks are healthy.
			seen, inserted, err := s.pullOpenPages(ctx, "poller", true)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				s.logger.Warn("backup poll failed", "err", err)
				continue
			}
			if inserted > 0 {
				s.logger.Info("backup poller caught missed webhook NDRs", "seen", seen, "new_inserted", inserted)
			}
		}
	}
}

func (s *Syncer) pullOpenPages(ctx context.Context, source string, stopOnAllKnown bool) (int, int, error) {
	page := 1
	totalSeen := 0
	totalNew := 0

	for {
		res, err := s.client.ListOpenNDRs(ctx, "", page, defaultPerPage)
		if err != nil {
			return totalSeen, totalNew, fmt.Errorf("fetch page %d: %w", page, err)
		}

		pageNew := 0
		for _, evt := range res.Items {
			totalSeen++
			isNew, err := s.IngestNDR(ctx, evt, source)
			if err != nil {
				s.logger.Warn("failed to ingest NDR", "ndr_id", evt.NDRID, "awb", evt.AWB, "err", err)
				continue
			}
			if isNew {
				pageNew++
				totalNew++
			}
		}

		// If the entire page was already in Postgres during backup polling, stop early to save RPM.
		if stopOnAllKnown && len(res.Items) > 0 && pageNew == 0 {
			break
		}
		if res.NextPage == nil || *res.NextPage <= page || len(res.Items) == 0 {
			break
		}
		page = *res.NextPage
	}

	return totalSeen, totalNew, nil
}
