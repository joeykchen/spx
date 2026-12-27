//go:build generate

package ispx

// Only the host controls debugging, input recording and replay.
//ixgo:exclude SetDebug
//ixgo:exclude PrepareInputRecording FinishInputRecording FinishInputRecordingJSON
//ixgo:exclude PrepareInputReplay EncodeInputReplay DecodeInputReplay

//go:generate go run github.com/joeykchen/ixgo2/cmd/ixgo2gen host -runtime -xgolib -o internal/hostgen -classpkg classes -classhooks SPX -- github.com/goplus/spx/v4/pkg/scratchcompat
