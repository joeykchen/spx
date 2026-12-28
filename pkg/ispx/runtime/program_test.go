package runtime

import "testing"

func TestInstantiateRequiresBytecode(t *testing.T) {
	if game, err := NewProgram(nil).Instantiate(); err == nil || game != nil {
		t.Fatalf("instantiated a game without bytecode: %v, %v", game, err)
	}
}
