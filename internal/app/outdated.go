package app

import (
	"context"
	"errors"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// Lister answers questions from the tags in the database. It reads neither photos nor Immich.
type Lister struct {
	Store  ports.MetadataStore
	Names  domain.Names
	Report Reporter
}

// Outdated reports the shots whose newest PureRAW file was made by a version before the given one.
// The prefix is a path inside the photo folder.
func (l Lister) Outdated(ctx context.Context, prefix string, version int) error {
	tags, err := l.Store.Tags(ctx, prefix, domain.CaptureTags())
	if err != nil {
		return err
	}
	if len(tags) == 0 {
		return errors.New("the database has no files in this scope: run scan first")
	}
	assets := make([]*domain.Asset, 0, len(tags))
	for path, found := range tags {
		asset := domain.NewAsset(domain.Source{ID: path, Path: path}, "", l.Names)
		asset.SetCapture(domain.NewCapture(found, nil))
		assets = append(assets, asset)
	}
	l.Report.outdated(domain.Outdated(assets, version), version)
	return nil
}
