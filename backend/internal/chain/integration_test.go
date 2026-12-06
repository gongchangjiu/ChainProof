package chain

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLocalContractIntegration(t *testing.T) {
	rpcURL := os.Getenv("CHAIN_RPC_URL")
	if rpcURL == "" {
		t.Skip("CHAIN_RPC_URL not set")
	}

	abiPath := os.Getenv("CONTRACT_ABI_PATH")
	if abiPath == "" {
		abiPath = "../../../src/deployment.json"
	}

	deployment, err := LoadDeployment(abiPath)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(rpcURL, deployment.Address, deployment.ABI)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stats, err := client.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stats: %+v", stats)

	submissions, err := client.AllSubmissions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("submissions: %d", len(submissions))

	assignments, err := client.Assignments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("assignments: %d", len(assignments))

	batches, err := client.Batches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("batches: %d", len(batches))

	if len(submissions) > 0 {
		first, err := client.FirstSubmissionByHash(ctx, submissions[0].FileHash)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil || first.ID != submissions[0].ID {
			t.Fatalf("unexpected first submission: %+v", first)
		}
		t.Logf("first submission: %+v", first)
	}
}
