package client

import (
	"testing"
)

func TestParseStoriesFromCometSSRHTML(t *testing.T) {
	sampleHTML := []byte(`<!doctype html><html><head></head><body>
<script type="application/json" data-sjs>{"require":[["ScheduledServerJS","handle",null,[{"__bbox":{"result":{"data":{"viewer":{"unified_stories_buckets":{"edges":[
  {"node":{
    "__typename":"DirectMessageStoryBucket",
    "id":"bucket_seen_1",
    "is_bucket_seen_by_viewer":true,
    "story_bucket_owner":{"id":"202","name":"Bob","profile_picture":{"uri":"https://cdn.example.com/bob.jpg"}},
    "unified_stories":{"count":1,"edges":[{"node":{
      "id":"card_bob_1",
      "creation_time":1735500000,
      "expiration_time":1735586400,
      "story_card_seen_state":{"is_seen_by_viewer":true},
      "message":{"text":"Good morning"},
      "attachments":[{"media":{"__typename":"Photo","image":{"uri":"https://cdn.example.com/bob_story.jpg"}}}]
    }}]}
  }},
  {"node":{
    "__typename":"StoryBucket",
    "id":"bucket_unseen_2",
    "story_bucket_seen_state":"UNSEEN",
    "story_bucket_owner":{"id":"303","name":"Alice","profile_picture":{"uri":"https://cdn.example.com/alice.jpg"}},
    "unified_stories":{"count":2,"edges":[
      {"node":{
        "id":"card_alice_vid",
        "creation_time":1735501000,
        "story_card_seen_state":{"is_seen_by_viewer":false},
        "attachments":[{"media":{
          "__typename":"Video",
          "playable_duration_in_ms":14500,
          "preferred_thumbnail":{"image":{"uri":"https://cdn.example.com/alice_thumb.jpg"}},
          "videoDeliveryResponseFragment":{"videoDeliveryResponseResult":{"progressive_urls":[
            {"progressive_url":"https://cdn.example.com/alice_hd.mp4","metadata":{"quality":"HD"}},
            {"progressive_url":"https://cdn.example.com/alice_sd.mp4","metadata":{"quality":"SD"}}
          ]}}
        }}]
      }},
      {"node":{
        "id":"card_alice_text",
        "creation_time":1735502000,
        "story_card_seen_state":{"is_seen_by_viewer":false},
        "message":{"text":"Hello BB10"},
        "text_format_metadata":{"background_color":"FF1877F2"}
      }}
    ]}
  }},
  {"node":{
    "__typename":"StoryBucket",
    "id":"bucket_self_0",
    "story_bucket_owner":{"id":"101","name":"Me"},
    "unified_stories":{"count":1,"edges":[{"node":{
      "id":"card_self_1",
      "creation_time":1735499000,
      "story_card_seen_state":{"is_seen_by_viewer":true},
      "attachments":[{"media":{"__typename":"Photo","previewImage":{"uri":"https://cdn.example.com/self.jpg"}}}]
    }}]}
  }}
]}}}}}}]]]}`+`</script>
</body></html>`)

	buckets, stats := parseStoriesFromHTML(sampleHTML, 101)
	if stats.jsonScripts != 1 {
		t.Fatalf("got jsonScripts=%d, want 1", stats.jsonScripts)
	}
	if len(buckets) != 3 {
		t.Fatalf("got %d buckets, want 3", len(buckets))
	}
	// Ordering: self first, then unseen, then seen.
	if buckets[0].ID != "bucket_self_0" || !buckets[0].IsSelf {
		t.Fatalf("expected self bucket first, got %+v", buckets[0])
	}
	if buckets[1].ID != "bucket_unseen_2" || !buckets[1].HasUnseen || buckets[1].UnseenCount != 2 {
		t.Fatalf("expected unseen Alice bucket second, got %+v", buckets[1])
	}
	if buckets[2].ID != "bucket_seen_1" || buckets[2].HasUnseen {
		t.Fatalf("expected seen Bob bucket third, got %+v", buckets[2])
	}

	aliceCards := buckets[1].cards
	if len(aliceCards) != 2 {
		t.Fatalf("got %d Alice cards, want 2", len(aliceCards))
	}
	if aliceCards[0].MediaType != "video" || !aliceCards[0].HasVideo {
		t.Fatalf("expected first Alice card to be video, got %+v", aliceCards[0])
	}
	if aliceCards[0].videoURL != "https://cdn.example.com/alice_sd.mp4" {
		t.Fatalf("expected SD progressive MP4 preferred for BB10, got %q", aliceCards[0].videoURL)
	}
	if aliceCards[0].imageURL != "https://cdn.example.com/alice_thumb.jpg" || aliceCards[0].DurationMs != 14500 {
		t.Fatalf("unexpected Alice video thumb/duration: %+v", aliceCards[0])
	}
	if aliceCards[1].MediaType != "text" || aliceCards[1].Caption != "Hello BB10" || aliceCards[1].BgColor != "#1877F2" {
		t.Fatalf("unexpected Alice text story card: %+v", aliceCards[1])
	}
	if !storyCardsHavePayload(aliceCards) {
		t.Fatal("expected hydrated Alice cards to count as full payload")
	}
	if storyCardsHavePayload([]StoryCard{{ID: "stub-only", MediaType: "photo"}}) {
		t.Fatal("stub card without media URL or caption must not be marked full")
	}
}

func TestStoriesPaginationDocIDAndSharedPostAndNoteParsing(t *testing.T) {
	jsChunk := []byte(`__d("StoriesSuspenseNavigationPaneRootWithEntryPointPaginationQuery$Parameters",[],(function(a,b,c,d,e,f){e.exports={kind:"PreloadableConcreteRequest",params:{id:"9876543210987654",metadata:{},name:"StoriesSuspenseNavigationPaneRootWithEntryPointPaginationQuery",operationKind:"query",text:null}}}),null);`)
	q := findStoriesPaginationQueryInBytes(jsChunk)
	if q.docID != "9876543210987654" || q.friendlyName != "StoriesSuspenseNavigationPaneRootWithEntryPointPaginationQuery" {
		t.Fatalf("unexpected discovered pagination query: %+v", q)
	}
	relayOpChunk := []byte(`__d("StoriesFeedbackAvatarPickerSearchResultsPaginationQuery_facebookRelayOperation",[],(function(a,b,c,d,e,f){e.exports="11111111111111111"}),null);__d("StoriesCometTrayPaginationQuery_facebookRelayOperation",[],(function(a,b,c,d,e,f){e.exports="24681357902468135"}),null);`)
	q2 := findStoriesPaginationQueryInBytes(relayOpChunk)
	if q2.docID != "24681357902468135" || q2.friendlyName != "StoriesCometTrayPaginationQuery" {
		t.Fatalf("unexpected discovered facebookRelayOperation query: %+v", q2)
	}

	// Shared post with nested photo inside attached_story + subattachments, and a Note-style text story.
	sampleHTML := []byte(`<html><body><script type="application/json" data-sjs>{"viewer":{"unified_stories_buckets":{"page_info":{"end_cursor":"CUR_NEXT_1","has_next_page":true},"edges":[
	  {"node":{"id":"b_shared","story_bucket_owner":{"id":"501","name":"Shared Author"},"unified_stories_with_notes":{"edges":[
	    {"node":{"id":"c_shared_post","creation_time":1735510000,"attached_story":{"message":{"text":"Check out this post"},"attachments":[{"subattachments":[{"media":{"__typename":"Photo","photo_image":{"uri":"https://cdn.example.com/shared_post_img.jpg"}}}]}]}}},
	    {"node":{"id":"c_note","creation_time":1735510500,"note_text":"Coffee time on BB10","story_default_background":{"color":"FF7C3AED"}}}
	  ]}}}
	]}}}</script></body></html>`)

	buckets, stats := parseStoriesFromHTML(sampleHTML, 101)
	if !stats.pagination.hasNextPage || stats.pagination.endCursor != "CUR_NEXT_1" {
		t.Fatalf("expected pagination cursor CUR_NEXT_1, got %+v", stats.pagination)
	}
	if len(buckets) != 1 || len(buckets[0].cards) != 2 {
		t.Fatalf("expected 1 bucket with 2 cards, got %+v", buckets)
	}
	cShared := buckets[0].cards[0]
	if cShared.imageURL != "https://cdn.example.com/shared_post_img.jpg" || cShared.Caption != "Check out this post" {
		t.Fatalf("expected shared post image & caption extracted, got %+v", cShared)
	}
	cNote := buckets[0].cards[1]
	if cNote.MediaType != "text" || cNote.Caption != "Coffee time on BB10" || cNote.BgColor != "#7C3AED" {
		t.Fatalf("expected note story parsed as text card with bg color, got %+v", cNote)
	}

	rsrcHTML := []byte(`<html><script type="application/json">{"hsrp":{"hblp":{"rsrcMap":{"a1":{"type":"js","src":"https://static.xx.fbcdn.net/rsrc.php/v3/a1.js"},"b2":{"type":"js","src":"https://static.xx.fbcdn.net/rsrc.php/v3/b2.js"}},"compMap":{"OtherMod":{"r":["a1"]},"StoriesCometTrayPaginationQuery$Parameters":{"r":["b2"]}}}}}</script></html>`)
	urls := extractTargetedStoryJSURLs(rsrcHTML)
	if len(urls) != 1 || urls[0] != "https://static.xx.fbcdn.net/rsrc.php/v3/b2.js" {
		t.Fatalf("expected targeted rsrcMap JS URL for Stories pagination, got %v", urls)
	}
}
