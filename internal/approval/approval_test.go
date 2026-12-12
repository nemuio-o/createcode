package approval

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestCLIApproverKeepsScannerAcrossCalls(t *testing.T) {
	c := &CLI{In: strings.NewReader("y\ny\n"), Out: io.Discard}
	ok1, err := c.Approve(context.Background(), "write", nil)
	if err != nil || !ok1 {
		t.Fatalf("first approve = %v, %v", ok1, err)
	}
	ok2, err := c.Approve(context.Background(), "bash", nil)
	if err != nil || !ok2 {
		t.Fatalf("second approve = %v, %v (input was over-read)", ok2, err)
	}
}

func TestCLIApproverDeniesOnNo(t *testing.T) {
	c := &CLI{In: strings.NewReader("n\n"), Out: io.Discard}
	ok, err := c.Approve(context.Background(), "write", nil)
	if err != nil || ok {
		t.Fatalf("expected deny, got %v, %v", ok, err)
	}
}
