package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/herlanai/omnigo"
)

func saveEML(ctx context.Context, app *omnigo.Application, raw []byte) (bool, error) {
	if app == nil {
		return false, errors.New("no desktop window")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	result, err := app.SaveDialog(ctx, omnigo.FileDialogOptions{
		DefaultPath:       filepath.Join(home, "Downloads", "OmniMail.eml"),
		Filters:           []omnigo.FileFilter{{Name: "Email", Extensions: []string{"eml"}}},
		CreateDirectories: true,
	})
	if err != nil || result.Canceled {
		return false, err
	}
	if len(result.Paths) != 1 || !strings.EqualFold(filepath.Ext(result.Paths[0]), ".eml") {
		return false, errors.New("invalid email file")
	}
	path := result.Paths[0]
	f, err := os.CreateTemp(filepath.Dir(path), ".omnimail-export-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, err
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return false, err
	}
	return true, nil
}
