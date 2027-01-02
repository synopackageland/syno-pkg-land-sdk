package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
)

func rootOwnedReadOnly(info os.FileInfo) bool {
	return ownedByRoot(info) && info.Mode().Perm()&0022 == 0
}

// approvedExecutorName is the root-only record of the approved executor: a
// hard link to it in runtime. The control task removes it when it installs a
// newly approved executor; the first start afterwards records that executor.
const approvedExecutorName = "executor.approved"

// approvedExecutor keeps runtime/executor the approved executor. With the
// previous task template a root task may copy other executor bytes into the
// runtime; such an executor restores the recorded one and answers its path
// to run instead. It answers "" when exe is the approved executor.
func approvedExecutor(ctx context.Context, exe string, trusted func(os.FileInfo) bool) (string, error) {
	runtime := filepath.Dir(exe)
	if filepath.Base(exe) != "executor" {
		return "", nil
	}
	record := filepath.Join(runtime, approvedExecutorName)
	info, err := os.Lstat(record)
	if os.IsNotExist(err) {
		if err := os.Link(exe, record); err != nil {
			log.Print("approved executor record unavailable")
		}
		return "", nil
	}
	if err != nil || !info.Mode().IsRegular() || !trusted(info) {
		return "", errors.New("approved executor record")
	}
	self, err := digestFile(ctx, exe, maxExecutorBytes)
	if err != nil {
		return "", err
	}
	approved, err := digestFile(ctx, record, maxExecutorBytes)
	if err != nil {
		return "", err
	}
	if self == approved {
		return "", nil
	}
	staged := filepath.Join(runtime, ".executor-restore")
	os.Remove(staged)
	if err := os.Link(record, staged); err != nil {
		return "", err
	}
	if err := os.Rename(staged, exe); err != nil {
		os.Remove(staged)
		return "", err
	}
	log.Print("executor restored: the runtime held an executor other than the approved one")
	return exe, nil
}
