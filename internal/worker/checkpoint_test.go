package worker

import (
	"testing"
	"time"
)

func TestCheckpointHashChainDetectsTampering(t *testing.T) {
	entries := []CheckpointEntry{{ID: 1, TxnID: "txn", AccountID: "1", Direction: "D", Amount: 100, Currency: "KES", CreatedAt: time.Unix(1, 0).UTC()}}
	first := ComputeCheckpointHash("", entries)
	entries[0].Amount = 101
	if ComputeCheckpointHash("", entries) == first {
		t.Fatal("tampering did not change checkpoint hash")
	}
}

func TestCheckpointHashChainDependsOnPreviousCheckpoint(t *testing.T) {
	entry := CheckpointEntry{ID: 2, TxnID: "txn", AccountID: "1", Direction: "C", Amount: 100, Currency: "KES", CreatedAt: time.Unix(2, 0).UTC()}
	if ComputeCheckpointHash("a", []CheckpointEntry{entry}) == ComputeCheckpointHash("b", []CheckpointEntry{entry}) {
		t.Fatal("hash chain ignored previous hash")
	}
}
