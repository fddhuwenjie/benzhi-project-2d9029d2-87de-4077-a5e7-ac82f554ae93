package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

func ComputeArchiveDigest(summary ArchiveSummary) (string, error) {
	summary.Digest = ""
	payload, err := json.Marshal(summary)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

func VerifyArchive(round *ProficiencyRound) error {
	if round == nil {
		return errors.New("轮次不能为空")
	}
	if round.Status != StatusClosed {
		return errors.New("轮次尚未关闭")
	}
	if round.Archive == nil {
		return errors.New("已关闭轮次缺少归档摘要")
	}
	if round.Archive.RoundID != round.ID || round.Archive.RoundTitle != round.Title || round.Archive.SampleCode != round.SampleCode {
		return errors.New("归档摘要与轮次标识不一致")
	}
	if round.Archive.FinalRevision != round.Revision {
		return errors.New("归档摘要修订号与轮次不一致")
	}
	if !round.Archive.ClosedAt.Equal(round.ClosedAt) {
		return errors.New("归档摘要关闭时间与轮次不一致")
	}
	expected, err := ComputeArchiveDigest(*round.Archive)
	if err != nil {
		return err
	}
	if expected != round.Archive.Digest {
		return errors.New("归档摘要指纹校验失败")
	}
	return nil
}
