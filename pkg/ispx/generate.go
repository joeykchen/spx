//go:build generate

package ispx

// Converted Scratch projects import these compatibility helpers.
//ixgo:package github.com/goplus/spx/v4/pkg/scratchcompat

// The VM runs loop and procedure bodies on the script coroutine.
//ixgo:source runtime_loops.go

// The generic lookup stays beside the native widget functions.
//ixgo:source XGot_Game_XGox_GetWidget

// Only the host controls debugging, input recording and replay.
//ixgo:exclude SetDebug
//ixgo:exclude PrepareInputRecording FinishInputRecording FinishInputRecordingJSON
//ixgo:exclude PrepareInputReplay EncodeInputReplay DecodeInputReplay

// Event and clone handlers need the original script object.
//ixgo:forward Game.Broadcast__1.data Game.BroadcastAndWait__1.data
//ixgo:forward SpriteImpl.Clone__1.data SpriteImpl.CloneWith.__xgo_optional_data

//go:generate go run github.com/joeykchen/ixgo2/cmd/ixgo2gen host -runtime -xgolib -o internal/hostgen -classpkg classes -classhooks SPX
