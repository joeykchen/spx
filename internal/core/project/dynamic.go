package project

// DynamicSprite identifies an interpreter-owned sprite and initializes its
// clones from their immediate source. S is the framework's Sprite interface.
type DynamicSprite[S any] interface {
	SPXClassName() string
	SPXCloneMain(source S)
}

// DynamicGroups resolves a stage group to its sprite class during preparation
// and publishes the instantiated sprites in stage order when applied.
type DynamicGroups[S any] interface {
	SPXGroupClass(name string) string
	SPXSetGroup(name string, sprites []S)
}

// DynamicFields gives monitors access to live game or sprite variables.
// Unknown names return nil. Wrapper fields stay private to the interpreter.
type DynamicFields interface {
	SPXFieldPtr(name string) any
}
