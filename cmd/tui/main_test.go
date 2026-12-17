package main

import "testing"

func TestStaleDraft(t *testing.T) {
	v := event{ID: "after-rain", Version: 2, Chapter: 12, Status: "reading"}
	merge(v)
	editing = v.ID
	editor.AddInputField("Chapter", "12", 8, nil, nil)
	newer := v
	newer.Version++
	newer.Chapter++
	merge(newer)
	merge(v)
	if records[0].Chapter != 13 || editing != "" || editor.GetFormItemCount() != 0 {
		t.Fatal("stale draft or reordered event")
	}
}
