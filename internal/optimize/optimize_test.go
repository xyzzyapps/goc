package optimize

import "testing"

func TestSelfMoveRemoved(t *testing.T) {
	if got := Assembly("movq %rax, %rax", ATT); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestDuplicateStoreRemoved(t *testing.T) {
	src := "movq %rax, -8(%rbp)\nmovq %rax, -8(%rbp)"
	want := "movq %rax, -8(%rbp)"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestOverwrittenStoreRemoved(t *testing.T) {
	src := "movq %rax, -8(%rbp)\nmovq %rbx, -8(%rbp)"
	want := "movq %rbx, -8(%rbp)"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestStoreBeforeReadKept(t *testing.T) {
	// addq reads the stored value, so the store must survive.
	src := "movq %rax, -8(%rbp)\naddq $1, -8(%rbp)"
	if got := Assembly(src, ATT); got != src {
		t.Fatalf("got %q, want %q", got, src)
	}
}

func TestStoreLoadForwardedToRegister(t *testing.T) {
	src := "movq %rax, -8(%rbp)\nmovq -8(%rbp), %rbx"
	want := "movq %rax, -8(%rbp)\nmovq %rax, %rbx"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLoadRematerializedFromSlot(t *testing.T) {
	src := "movq -16(%rbp), %rax\nmovq %rax, -8(%rbp)\nmovq $5, %rax\nmovq -8(%rbp), %rcx"
	want := "movq -16(%rbp), %rax\nmovq %rax, -8(%rbp)\nmovq $5, %rax\nmovq -16(%rbp), %rcx"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRematInvalidAfterOverwrite(t *testing.T) {
	src := "movq -16(%rbp), %rax\nmovq %rax, -8(%rbp)\nmovq $0, %rax\nmovq %rax, -16(%rbp)\nmovq -8(%rbp), %rcx"
	if got := Assembly(src, ATT); got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}

func TestLoadRematerializedFromLea(t *testing.T) {
	src := "leaq -16(%rbp), %rax\nmovq %rax, -8(%rbp)\nmovq $0, %rax\nmovq -8(%rbp), %rcx"
	want := "leaq -16(%rbp), %rax\nmovq %rax, -8(%rbp)\nmovq $0, %rax\nleaq -16(%rbp), %rcx"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJumpToNextLabelRemoved(t *testing.T) {
	src := "jmp .L1\n.L1:\nmovq %rax, %rax"
	want := ".L1:"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLoadForwardedFromEarlierLoad(t *testing.T) {
	src := "movq -8(%rbp), %rax\nmovq -8(%rbp), %rbx"
	want := "movq -8(%rbp), %rax\nmovq %rax, %rbx"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPlan9SelfMoveAndForwarding(t *testing.T) {
	src := "MOVQ AX, AX\nMOVQ $0, BX\nMOVQ BX, -8(SP)\nMOVQ -8(SP), CX"
	want := "MOVQ $0, BX\nMOVQ BX, -8(SP)\nMOVQ BX, CX"
	if got := Assembly(src, Plan9); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPlan9FPSlotNotTracked(t *testing.T) {
	src := "MOVQ AX, ret+8(FP)\nMOVQ $1, AX"
	if got := Assembly(src, Plan9); got != src {
		t.Fatalf("got %q, want %q", got, src)
	}
}

func TestUntrackedOperandsNotConflated(t *testing.T) {
	// Each FP-relative load is an unknown value: they must never be treated
	// as equal just because neither is tracked.
	src := "MOVQ a+0(FP), AX\nMOVQ AX, 8(SP)\nMOVQ a+8(FP), AX\nMOVQ AX, 16(SP)"
	if got := Assembly(src, Plan9); got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}

func TestMOVSDNotForwardedToGPR(t *testing.T) {
	src := "MOVQ AX, 8(SP)\nMOVSD 8(SP), X0"
	if got := Assembly(src, Plan9); got != src {
		t.Fatalf("got %q, want %q", got, src)
	}
}

func TestIndirectStoreInvalidatesTrackedSlots(t *testing.T) {
	// (AX) may alias 8(SP): after the indirect store the earlier constant must
	// not be rematerialized for the final load.
	src := "MOVQ $0, 8(SP)\nLEAQ 8(SP), AX\nMOVQ $42, (AX)\nMOVQ 8(SP), BX"
	if got := Assembly(src, Plan9); got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}

func TestCopyCoalescing(t *testing.T) {
	src := "movq $3, %rax\nmovq %rax, %rcx\nmovq -8(%rbp), %rax"
	want := "movq $3, %rcx\nmovq -8(%rbp), %rax"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestDeadMoveRemoved(t *testing.T) {
	src := "movq $1, %rax\nmovq $2, %rax"
	want := "movq $2, %rax"
	if got := Assembly(src, ATT); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCoalesceKeepsLiveIntermediate(t *testing.T) {
	// %rax is read after the second move, so the pair must not be fused.
	src := "movq $3, %rax\nmovq %rax, %rcx\naddq %rax, %rcx"
	if got := Assembly(src, ATT); got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}

func TestCoalesceKeepsAddressRegister(t *testing.T) {
	// CX is the base of the indirect store, so it is live and must not be
	// treated as dead.
	src := "MOVQ AX, CX\nMOVQ $80, AX\nMOVL AX, (CX)"
	if got := Assembly(src, Plan9); got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}

func TestCoalesceKeepsATTAddressRegister(t *testing.T) {
	src := "leaq -8(%rbp), %rax\nmovq %rax, %rcx\nmovq $80, %rax\nmovl %eax, (%rcx)"
	if got := Assembly(src, ATT); got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}
