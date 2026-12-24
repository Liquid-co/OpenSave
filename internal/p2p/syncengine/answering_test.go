package syncengine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

// The question stays open until the other device's save is here. Answered again
// in the meantime, in a second window or in the terminal, both answers wrote
// into the save at once.
func TestAnswering_ASecondAnswerIsRefusedWhileTheFirstIsCarriedOut(t *testing.T) {
	env := setupEngine(t)
	for i := range 8 {
		write(t, env.localDir, fmt.Sprintf("%d.sav", i), fmt.Sprintf("mine %d", i))
		write(t, env.remoteDir, fmt.Sprintf("%d.sav", i), fmt.Sprintf("theirs %d", i))
	}
	if res, err := env.engine.SyncWithPeer(context.Background(), "game1", env.peer); err != nil || res.Status != "conflict" {
		t.Fatalf("setup: %+v, %v, want a conflict", res, err)
	}
	var once sync.Once
	var second error
	during := false
	env.transport.onFetchBlocks = func() {
		once.Do(func() {
			during = env.engine.Answering("game1", "")
			_, second = env.engine.ResolveConflict(context.Background(), "game1", env.peer.ID, "keep-remote")
		})
	}
	if _, err := env.engine.ResolveConflict(context.Background(), "game1", env.peer.ID, "keep-remote"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(second, ErrAnswering) || !during {
		t.Errorf("the second answer: %v (being answered: %v), want it refused", second, during)
	}
	if env.engine.Answering("game1", "") {
		t.Error("still said to be answered")
	}
	if hashOf(t, env.localDir) != hashOf(t, env.remoteDir) {
		t.Error("the save here is not the one chosen")
	}
}
