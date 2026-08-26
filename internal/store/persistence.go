package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/domain"
)

const (
	eventsFilename = "events.jsonl"
	snapshotDir    = "snapshots"
	idempotencyDir = "idempotency"
)

func (r *Repository) prepare() error {
	if strings.TrimSpace(r.dir) == "" {
		return errors.New("数据目录不能为空")
	}
	if err := os.MkdirAll(filepath.Join(r.dir, snapshotDir), 0o750); err != nil {
		return fmt.Errorf("创建快照目录: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(r.dir, idempotencyDir), 0o750); err != nil {
		return fmt.Errorf("创建幂等目录: %w", err)
	}
	eventsPath := filepath.Join(r.dir, eventsFilename)
	file, err := os.OpenFile(eventsPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return fmt.Errorf("创建事件文件: %w", err)
	}
	return file.Close()
}

func (r *Repository) recover() error {
	file, err := os.Open(filepath.Join(r.dir, eventsFilename))
	if err != nil {
		return fmt.Errorf("打开事件文件: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		if len(strings.TrimSpace(scanner.Text())) == 0 {
			continue
		}
		var record eventRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			return fmt.Errorf("事件文件第 %d 行无效: %w", line, err)
		}
		if record.Event.RoundID == "" || record.Event.RequestID == "" {
			return fmt.Errorf("事件文件第 %d 行缺少业务标识", line)
		}
		expected := int64(len(r.events[record.Event.RoundID]) + 1)
		if record.Event.Revision != expected || record.Snapshot.Revision != expected {
			return fmt.Errorf("轮次 %s 修订不连续：期望 %d，实际 %d", record.Event.RoundID, expected, record.Event.Revision)
		}
		if record.Snapshot.ID != record.Event.RoundID {
			return fmt.Errorf("事件文件第 %d 行快照归属不一致", line)
		}
		round := record.Snapshot
		r.rounds[round.ID] = &round
		r.events[round.ID] = append(r.events[round.ID], record.Event)
		key := idempotencyKey(round.ID, record.Event.RequestID)
		if previous, exists := r.idempotency[key]; exists && (previous.Operation != record.Operation || previous.Fingerprint != record.Fingerprint) {
			return fmt.Errorf("轮次 %s 的 request_id %s 对应多个操作", round.ID, record.Event.RequestID)
		}
		r.idempotency[key] = idempotencyRecord{
			RoundID: round.ID, RequestID: record.Event.RequestID, Operation: record.Operation,
			Fingerprint: record.Fingerprint,
			Revision:    round.Revision, Snapshot: round,
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("读取事件文件: %w", err)
	}
	if err := r.verifySnapshots(); err != nil {
		return err
	}
	if err := r.verifyIdempotencyFiles(); err != nil {
		return err
	}
	_, err = r.checkIntegrityLocked()
	return err
}

func (r *Repository) verifySnapshots() error {
	for id, recovered := range r.rounds {
		path := filepath.Join(r.dir, snapshotDir, safeName(id)+".json")
		payload, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			if err := r.writeSnapshot(recovered); err != nil {
				return fmt.Errorf("恢复轮次 %s 快照: %w", id, err)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("读取轮次 %s 快照: %w", id, err)
		}
		var snapshot domain.ProficiencyRound
		if err := json.Unmarshal(payload, &snapshot); err != nil {
			return fmt.Errorf("轮次 %s 快照无效: %w", id, err)
		}
		recoveredPayload, err := json.Marshal(recovered)
		if err != nil {
			return err
		}
		snapshotPayload, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		if !bytes.Equal(snapshotPayload, recoveredPayload) {
			if err := r.writeSnapshot(recovered); err != nil {
				return fmt.Errorf("修复轮次 %s 快照: %w", id, err)
			}
		}
	}
	return nil
}

func (r *Repository) verifyIdempotencyFiles() error {
	entries, err := os.ReadDir(filepath.Join(r.dir, idempotencyDir))
	if err != nil {
		return fmt.Errorf("读取幂等目录: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		var persisted idempotencyRecord
		path := filepath.Join(r.dir, idempotencyDir, entry.Name())
		if err := readOneJSON(path, &persisted); err != nil {
			return fmt.Errorf("幂等记录 %s 无效: %w", entry.Name(), err)
		}
		recovered, ok := r.idempotency[idempotencyKey(persisted.RoundID, persisted.RequestID)]
		if !ok {
			return fmt.Errorf("幂等记录 %s 缺少对应审计事件", entry.Name())
		}
		persistedPayload, _ := json.Marshal(persisted)
		recoveredPayload, _ := json.Marshal(recovered)
		if !bytes.Equal(persistedPayload, recoveredPayload) {
			return fmt.Errorf("幂等记录 %s 与审计事件恢复结果不一致", entry.Name())
		}
	}
	return nil
}

func (r *Repository) appendEvent(record eventRecord) error {
	file, err := os.OpenFile(filepath.Join(r.dir, eventsFilename), os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(file)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(record); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func (r *Repository) writeSnapshot(round *domain.ProficiencyRound) error {
	payload, err := json.Marshal(round)
	if err != nil {
		return err
	}
	return atomicJSON(filepath.Join(r.dir, snapshotDir, safeName(round.ID)+".json"), payload)
}

func (r *Repository) writeIdempotency(record idempotencyRecord) error {
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	name := safeName(record.RoundID + "-" + record.RequestID)
	return atomicJSON(filepath.Join(r.dir, idempotencyDir, name+".json"), payload)
}

func atomicJSON(path string, payload []byte) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(payload); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write([]byte("\n")); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Chmod(0o640); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		return err
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func safeName(value string) string {
	var b strings.Builder
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' {
			b.WriteRune(char)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func readOneJSON(path string, target any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 8*1024*1024))
	return decoder.Decode(target)
}
