/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package spx

import (
	"context"
	"slices"
	"sync"

	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/internal/engine/ui"
)

type questionView struct {
	request *pendingQuestion
	bubble  bubbleToken
}

func (p *Game) ask(sprite *SpriteImpl, text string) {
	ctx := context.Background()
	thread := scheduler.Caller()
	if thread != nil {
		ctx = thread.Context()
	}
	request := &pendingQuestion{ctx: ctx, text: text, sprite: sprite, ready: scheduler.NewLatch()}
	p.dialogState.questions.add(request)
	defer p.dialogState.questions.remove(request)
	if thread == nil {
		p.syncQuestions()
	}
	request.ready.Wait()
	if !request.answered {
		scheduler.StopCurrent()
	}
}

// syncQuestions runs with visual synchronization, never in a canceled script's
// cleanup. Only the front request owns the panel and its optional speech bubble.
func (p *Game) syncQuestions() {
	next := p.dialogState.questions.front()
	view := &p.dialogState.view
	if next == view.request {
		return
	}
	if previous := view.request; previous != nil {
		p.dialogState.AskPanel.Hide()
		view.retireBubble()
	}
	*view = questionView{request: next}
	if next == nil {
		return
	}
	if p.dialogState.AskPanel == nil {
		p.dialogState.AskPanel = ui.NewUiAsk()
		p.scene.add(p.dialogState.AskPanel)
	}
	inBubble := next.sprite != nil && next.sprite.Visible()
	if inBubble {
		view.bubble = next.sprite.sayOrThink(next.text, ui.StyleSay)
	}
	shown := *view
	p.dialogState.AskPanel.Show(!inBubble, next.text, func(answer string) {
		// Retire only this prompt's speech before its script can resume.
		shown.retireBubble()
		p.dialogState.questions.submit(next, answer)
	})
}

func (p *Game) updateQuestions() {
	p.syncQuestions()
	if p.dialogState.view.request != nil {
		p.dialogState.AskPanel.Update()
	}
}

func (v questionView) retireBubble() {
	if v.bubble.bubble != nil {
		v.request.sprite.components.bubble.stopTextIfCurrent(v.bubble)
	}
}

type pendingQuestion struct {
	ctx      context.Context
	text     string
	sprite   *SpriteImpl
	ready    *coroutine.Latch
	answered bool
}

// questionQueue owns data shared by scripts and engine answer callbacks.
// Presentation state stays outside the queue on the visual synchronization path.
type questionQueue struct {
	mu     sync.Mutex
	items  []*pendingQuestion
	answer string
}

func (q *questionQueue) add(request *pendingQuestion) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = append(q.items, request)
}

func (q *questionQueue) remove(request *pendingQuestion) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if request.answered {
		return
	}
	if i := slices.Index(q.items, request); i >= 0 {
		q.items = slices.Delete(q.items, i, i+1)
	}
}

func (q *questionQueue) front() *pendingQuestion {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) != 0 {
		if request := q.items[0]; request.ctx.Err() == nil {
			return request
		}
		q.items[0] = nil
		q.items = q.items[1:]
	}
	return nil
}

func (q *questionQueue) submit(request *pendingQuestion, answer string) {
	q.mu.Lock()
	if len(q.items) == 0 || q.items[0] != request || request.ctx.Err() != nil {
		q.mu.Unlock()
		return
	}
	q.answer = answer
	request.answered = true
	q.items[0] = nil
	q.items = q.items[1:]
	q.mu.Unlock()
	request.ready.Open()
}

func (q *questionQueue) answerText() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.answer
}

func (q *questionQueue) clear(resetAnswer bool) {
	q.mu.Lock()
	items := q.items
	q.items = nil
	if resetAnswer {
		q.answer = ""
	}
	q.mu.Unlock()
	for _, request := range items {
		request.ready.Open()
	}
}
