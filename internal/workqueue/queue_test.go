package workqueue_test

import (
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/workqueue"
)

func TestAddDeduplicatesQueuedKeys(t *testing.T) {
	q := workqueue.New[int]()
	q.Add(1)
	q.Add(1)
	q.Add(2)
	if q.Len() != 2 {
		t.Fatalf("esperava 2 itens, veio %d", q.Len())
	}
}

func TestKeyAddedWhileProcessingIsRequeuedOnDone(t *testing.T) {
	q := workqueue.New[int]()
	q.Add(1)
	key, _ := q.Get()
	q.Add(1)
	if q.Len() != 0 {
		t.Fatal("item em processamento não pode voltar à fila antes do Done")
	}
	q.Done(key)
	if q.Len() != 1 {
		t.Fatal("item adicionado durante o processamento deve voltar no Done")
	}
}

func TestShutDownReleasesWaitingWorkers(t *testing.T) {
	q := workqueue.New[int]()
	done := make(chan bool)
	go func() {
		_, ok := q.Get()
		done <- ok
	}()
	q.ShutDown()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("Get deveria indicar encerramento")
		}
	case <-time.After(time.Second):
		t.Fatal("worker ficou preso depois do ShutDown")
	}
}

func TestBackoffGrowsAndCaps(t *testing.T) {
	b := workqueue.NewBackoff[int](time.Second, 5*time.Second)
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second}
	for i, w := range want {
		if got := b.Next(7); got != w {
			t.Fatalf("tentativa %d: esperava %s, veio %s", i, w, got)
		}
	}
	b.Forget(7)
	if got := b.Next(7); got != time.Second {
		t.Fatalf("depois do Forget esperava 1s, veio %s", got)
	}
}
