package main

// position is the place of a history pane. The zero value follows the newest bucket.
type position struct {
	pinned bool
	bucket int64 // used only when pinned
}

// bounds are the values of the history view that shows.
type bounds struct {
	oldest, newest int64
	slots          int // low uses a value below 1 as 1
}

// low is the anchor that puts the oldest bucket in the leftmost slot.
func (b bounds) low() int64 {
	return min(b.oldest+int64(max(b.slots, 1))-1, b.newest)
}

func (b bounds) clamp(bucket int64) int64 { return min(max(bucket, b.low()), b.newest) }

func (b bounds) positionAt(target int64) position {
	if target == b.newest {
		return position{}
	}
	return position{pinned: true, bucket: target}
}

func (b bounds) home() position { return b.positionAt(b.low()) }

func (bounds) end() position { return position{} }

func (p position) anchor(b bounds) int64 {
	if !p.pinned {
		return b.newest
	}
	return b.clamp(p.bucket)
}

func (p position) normalize(b bounds) position { return b.positionAt(p.anchor(b)) }

func (p position) move(d int64, b bounds) position { return b.positionAt(b.clamp(p.anchor(b) + d)) }
