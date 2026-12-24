package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/danfeideliaoji/Lore/internal/studio"
	"github.com/danfeideliaoji/Lore/internal/worldbook"
)

// A selected project always wins over old saves and optional preloads.
func openWorkspace(cfg studio.LLMConfig, projectsRoot, legacyRoot, cardPath, booksRoot, bookID string) (*studio.Service, bool, error) {
	svc, err := studio.NewProjectService(cfg, nil, projectsRoot, legacyRoot, booksRoot)
	if err != nil {
		return nil, false, err
	}
	has := svc.GetSession().HasCard
	if has {
		return svc, true, nil
	}
	// Preload only the untouched default project, never another selected work.
	catalog, err := svc.Projects(context.Background())
	if err != nil {
		svc.Close()
		return nil, false, err
	}
	project, err := svc.Project(context.Background())
	if err != nil {
		svc.Close()
		return nil, false, err
	}
	if len(catalog.Items) != 1 || project.Title != "我的作品" || project.Description != "" || project.Outline != "" || len(project.Chapters) > 0 || len(project.Characters) > 0 || cardPath == "" {
		return svc, false, nil
	}
	data, err := os.ReadFile(cardPath)
	if err != nil {
		svc.Close()
		return nil, false, err
	}
	var books *worldbook.Store
	if bookID != "" {
		if booksRoot == "" {
			booksRoot = filepath.Join(filepath.Dir(legacyRoot), "worldbooks")
		}
		books, err = worldbook.NewStore(booksRoot)
		if err != nil {
			svc.Close()
			return nil, false, err
		}
	}
	if _, err = svc.LoadCardSession(context.Background(), cardPath, data, books, bookID); err != nil {
		svc.Close()
		return nil, false, err
	}
	return svc, false, nil
}
