package clock

import (
	"context"
	"time"
)

const stub = "clock: not implemented (F00-U01)"

func System() Clock { panic(stub) }

func Fake(start time.Time) *FakeClock { panic(stub) }

func From(ctx context.Context) Clock { panic(stub) }

func (f *FakeClock) Now() time.Time { panic(stub) }

func (f *FakeClock) Advance(d time.Duration) { panic(stub) }

func (f *FakeClock) Set(t time.Time) { panic(stub) }
