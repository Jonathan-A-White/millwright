package apptest

import (
	"context"

	"github.com/Jonathan-A-White/millwright/application"
)

// UnfinishedStories implements application.UnfinishedLister: every story the fake
// holds that is not closed, epics and formula steps left out, in the order they
// arrived, each with every blocker, a closed one too.
func (f *FakeTracker) UnfinishedStories(_ context.Context) ([]application.StoryDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count("UnfinishedStories")
	if f.Err != nil {
		return nil, f.Err
	}
	var unfinished []application.StoryDetail
	for _, id := range f.order {
		d := f.stories[id].detail
		if d.IsEpic || application.IsPouredID(id) || d.Status == StatusClosed {
			continue
		}
		d.CommentCount = len(f.stories[id].comments)
		d.Needs = append([]string(nil), f.stories[id].needs...)
		unfinished = append(unfinished, d)
	}
	return unfinished, nil
}
