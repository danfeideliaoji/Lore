package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/danfeideliaoji/Lore/internal/storymemory"
)

const maxModelConfigBytes = 64 * 1024

var (
	ErrModelConfigPersist = errors.New("模型设置未能保存到本机，当前设置保持不变")
	ErrModelConfigUnknown = errors.New("模型设置落盘结果待确认，请重启服务后检查；当前进程仍使用原设置")
)

type modelConfigRecord struct {
	Version         int    `json:"version"`
	APIBase         string `json:"api_base"`
	Model           string `json:"model"`
	ThinkingMode    string `json:"thinking_mode,omitempty"`
	PlanningEnabled *bool  `json:"planning_enabled"`
	MaxTurnCalls    int    `json:"max_turn_calls"`
	KeyEncoding     string `json:"key_encoding"`
	ProtectedKey    string `json:"protected_key"`
}
type modelConfigFile struct {
	path     string
	replace  func(string, string) error
	poisoned bool
}

// EnableModelConfigPersistence restores and binds workspace settings before serving requests.
func (s *Service) EnableModelConfigPersistence(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return storymemory.ErrClosed
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	store := &modelConfigFile{path: absolute, replace: replaceModelConfigFile}
	cfg, err := store.load()
	if err != nil {
		return fmt.Errorf("读取本地模型设置失败（原文件已保留）: %w", err)
	}
	if cfg != nil {
		s.llmConfig = copyLLMConfig(*cfg)
	}
	s.modelConfig = store
	return nil
}
func (f *modelConfigFile) checkPath() error {
	parent, err := os.Lstat(filepath.Dir(f.path))
	if err != nil {
		return err
	}
	if !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("模型配置目录无效")
	}
	info, err := os.Lstat(f.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("模型配置必须是普通文件")
	}
	return nil
}
func (f *modelConfigFile) load() (*LLMConfig, error) {
	if err := f.checkPath(); err != nil {
		return nil, err
	}
	file, err := os.Open(f.path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxModelConfigBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxModelConfigBytes {
		return nil, fmt.Errorf("本地模型配置过大")
	}
	var record modelConfigRecord
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&record); err != nil {
		return nil, err
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("需提供单个模型配置对象")
	}
	if record.Version != 1 || record.PlanningEnabled == nil || record.MaxTurnCalls < 1 || record.MaxTurnCalls > MaxTurnCallsLimit {
		return nil, fmt.Errorf("本地模型配置版本或预算无效")
	}
	key, err := unprotectModelKey(record.KeyEncoding, record.ProtectedKey)
	if err != nil {
		return nil, fmt.Errorf("本机无法读取已保存的密钥: %w", err)
	}
	return &LLMConfig{APIBase: record.APIBase, Model: record.Model, APIKey: key, ThinkingMode: record.ThinkingMode, PlanningEnabled: record.PlanningEnabled, MaxTurnCalls: record.MaxTurnCalls}, nil
}
func (f *modelConfigFile) save(ctx context.Context, cfg LLMConfig) error {
	if f.poisoned {
		return ErrModelConfigUnknown
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := f.checkPath(); err != nil {
		return errors.Join(ErrModelConfigPersist, err)
	}
	if len(cfg.APIKey) > maxModelConfigBytes {
		return ErrModelConfigPersist
	}
	kind, key, err := protectModelKey(cfg.APIKey)
	if err != nil {
		return errors.Join(ErrModelConfigPersist, err)
	}
	enabled := cfg.planningEnabled()
	record := modelConfigRecord{1, cfg.APIBase, cfg.Model, cfg.ThinkingMode, &enabled, cfg.maxTurnCalls(), kind, key}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return errors.Join(ErrModelConfigPersist, err)
	}
	if len(data)+1 > maxModelConfigBytes {
		return ErrModelConfigPersist
	}
	file, err := os.CreateTemp(filepath.Dir(f.path), ".model-config-save-")
	if err != nil {
		return errors.Join(ErrModelConfigPersist, err)
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if _, err = file.Write(append(data, '\n')); err == nil {
		err = file.Sync()
	}
	err = errors.Join(err, file.Close())
	if err != nil {
		return errors.Join(ErrModelConfigPersist, err)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = f.replace(tmp, f.path); err != nil {
		f.poisoned = true
		return errors.Join(ErrModelConfigUnknown, err)
	}
	return nil
}
