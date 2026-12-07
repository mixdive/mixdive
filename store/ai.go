package store

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
)

// GetAISettings reads the server's AI provider settings; nil (and no
// error) when nobody has connected one.
func (s *Store) GetAISettings(ctx context.Context) (*models.AISettings, error) {
	var a models.AISettings
	err := s.Platform(ColConfig).FindOne(ctx, bson.M{"_id": models.AISettingsId}).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// SaveAISettings writes the AI provider settings whole.
func (s *Store) SaveAISettings(ctx context.Context, a *models.AISettings) error {
	a.Id = models.AISettingsId
	a.UpdatedAt = time.Now().UTC()
	_, err := s.Platform(ColConfig).ReplaceOne(ctx, bson.M{"_id": models.AISettingsId}, a,
		options.Replace().SetUpsert(true))
	return err
}

// DeleteAISettings turns AI off: the provider, model and key are removed.
func (s *Store) DeleteAISettings(ctx context.Context) error {
	_, err := s.Platform(ColConfig).DeleteOne(ctx, bson.M{"_id": models.AISettingsId})
	return err
}

// MonthKey names the UTC month t falls in, as AIUsage ids it ("2026-12").
func MonthKey(t time.Time) string { return t.UTC().Format("2006-01") }

// MonthStart is the first moment of the UTC month t falls in.
func MonthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// AIUsageOf reads one month's AI spending; a zero AIUsage when nothing was
// asked that month.
func (s *Store) AIUsageOf(ctx context.Context, month string) (models.AIUsage, error) {
	u := models.AIUsage{Id: month}
	err := s.Platform(ColAIUsage).FindOne(ctx, bson.M{"_id": month}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return u, nil
	}
	return u, err
}

// RecordAIUsage adds one answer to its month's spending. usd is nil when
// the model's price is unknown.
func (s *Store) RecordAIUsage(ctx context.Context, at time.Time, in, out int, usd *float64) error {
	inc := bson.M{"questions": 1, "input_tokens": in, "output_tokens": out}
	if usd != nil {
		inc["usd"] = *usd
	} else {
		inc["unpriced"] = 1
	}
	_, err := s.Platform(ColAIUsage).UpdateOne(ctx, bson.M{"_id": MonthKey(at)}, bson.M{"$inc": inc},
		options.Update().SetUpsert(true))
	return err
}

// GetMCPSettings reads how assistants may reach the server; the defaults
// (everything on) when nobody changed them.
func (s *Store) GetMCPSettings(ctx context.Context) (*models.MCPSettings, error) {
	m := models.MCPSettings{Id: models.MCPSettingsId}
	err := s.Platform(ColConfig).FindOne(ctx, bson.M{"_id": models.MCPSettingsId}).Decode(&m)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, err
	}
	return &m, nil
}

// SaveMCPSettings writes the MCP settings whole.
func (s *Store) SaveMCPSettings(ctx context.Context, m *models.MCPSettings) error {
	m.Id = models.MCPSettingsId
	_, err := s.Platform(ColConfig).ReplaceOne(ctx, bson.M{"_id": models.MCPSettingsId}, m,
		options.Replace().SetUpsert(true))
	return err
}

// SettleDetectedVersion closes the drafts waiting for a description of an
// app version once an entry that describes it arrives (a deploy script's
// or a GitHub release): the draft is dismissed, the describing entry
// stands. appId "" settles the drafts of every app.
func (s *Store) SettleDetectedVersion(ctx context.Context, sc Scope, appId, version string) error {
	if version == "" {
		return nil
	}
	filter := bson.M{"source": models.SourceDetected, "status": models.EntryNeedsDescription, "app_version": version}
	if appId != "" {
		filter["apps"] = appId
	}
	_, err := s.Data(sc).C(ColTimeline).UpdateMany(ctx, filter, bson.M{"$set": bson.M{"status": models.EntryDismissed}})
	return err
}
