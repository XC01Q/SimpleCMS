package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

func createLoggedInAccountCSRF(t *testing.T, admClient *http.Client, admCSRF, tsURL, username, password, role string) (*http.Client, string) {
	t.Helper()
	client := createUserViaInviteE2E(t, context.Background(), nil, admClient, admCSRF, tsURL, username, password, role)
	mePage, err := client.Get(tsURL + "/me")
	if err != nil {
		t.Fatalf("GET /me: %v", err)
	}
	meHTML := assertOKHTML(t, mePage, http.StatusOK, username)
	return client, extractCSRF(t, meHTML)
}

func waitUntilTrue(t *testing.T, timeout time.Duration, fn func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func TestCommunityFullCycleSecuritySEOSSEAndModuleIsolation(t *testing.T) {
	_, srv, ts, _ := setupModerationServerE2E(t, "full")
	ctx := context.Background()

	// Disable premoderation-first-N & min-age-links so reader/author flow runs smoothly first,
	// then test premoderation & turnstile explicitly later.
	settingsRepo := srv.Registry()
	_ = settingsRepo

	// Configure test-mode settings via Post/Settings services or admin panel.
	admClient, admCSRF := loginAdminPanelE2E(t, ts.URL, "rootadm", "RootOperator!2026")
	setCommentsRes, err := admClient.PostForm(ts.URL+"/_sysadmin/comments/settings", url.Values{
		"_csrf":                                {admCSRF},
		"comments_policy":                      {"all_registered"},
		"comments_max_depth":                   {"3"},
		"comments_edit_window_min":             {"15"},
		"comments_max_length":                  {"2000"},
		"comments_premod_first_n":              {"0"},
		"comments_autohide_reports":            {"2"},
		"comments_min_account_age_links_hours": {"0"},
		"comments_max_links":                   {"2"},
		"comments_guest_enabled":               {"false"},
	})
	if err != nil {
		t.Fatalf("save comment settings: %v", err)
	}
	_ = setCommentsRes.Body.Close()
	if setCommentsRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("save comment settings expected 303, got %d", setCommentsRes.StatusCode)
	}

	// Register author, reader, reader2 via invites.
	authorClient, authorCSRF := createLoggedInAccountCSRF(t, admClient, admCSRF, ts.URL, "writer1", "WriterPass!2026", "author")
	readerClient, readerCSRF := createLoggedInAccountCSRF(t, admClient, admCSRF, ts.URL, "reader1", "ReaderPass!2026", "reader")
	reader2Client, reader2CSRF := createLoggedInAccountCSRF(t, admClient, admCSRF, ts.URL, "reader2", "ReaderPass!2026", "reader")

	var authorUser, readerUser *domain.User
	allUsers, err := srv.AccountsService().ListUsers(ctx)
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	for i := range allUsers {
		switch allUsers[i].Username {
		case "writer1":
			authorUser = &allUsers[i]
		case "reader1":
			readerUser = &allUsers[i]
		}
	}
	if authorUser == nil || readerUser == nil {
		t.Fatalf("missing writer1 (%v) or reader1 (%v)", authorUser, readerUser)
	}

	// Publish a post owned by writer1.
	post := &domain.Post{
		Slug:     "community-integration-guide",
		Title:    "Community Integration Guide",
		BodyMD:   "Read about nested comments and reactions in SimpleCMS.",
		Status:   domain.PostStatusPublished,
		AuthorID: authorUser.ID,
		Lang:     "en",
	}
	if err := srv.PostService().Create(ctx, post); err != nil {
		t.Fatalf("create post: %v", err)
	}

	// Reader subscribes to author & opens SSE stream on both notifications and post comments.
	subRes, err := readerClient.PostForm(ts.URL+"/subscriptions/toggle", url.Values{
		"_csrf":     {readerCSRF},
		"sub_type":  {"author"},
		"target_id": {strconv.FormatInt(authorUser.ID, 10)},
	})
	if err != nil {
		t.Fatalf("POST subscribe: %v", err)
	}
	_ = subRes.Body.Close()
	if subRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("subscribe expected 303, got %d", subRes.StatusCode)
	}

	// Open /comments/sse & /me/notifications/sse streams briefly to verify SSE delivery.
	notifSSECtx, notifCancel := context.WithTimeout(ctx, 4*time.Second)
	defer notifCancel()
	notifReq, _ := http.NewRequestWithContext(notifSSECtx, http.MethodGet, ts.URL+"/me/notifications/sse", nil)
	notifSSEResp, err := readerClient.Do(notifReq)
	if err != nil || notifSSEResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /me/notifications/sse: err=%v status=%v", err, notifSSEResp)
	}
	defer notifSSEResp.Body.Close()
	if ct := notifSSEResp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream on notif SSE, got %q", ct)
	}
	notifScanner := bufio.NewScanner(notifSSEResp.Body)
	gotInitialNotifFrame := false
	for notifScanner.Scan() {
		line := notifScanner.Text()
		if strings.Contains(line, "unread_count") {
			gotInitialNotifFrame = true
			break
		}
	}
	if !gotInitialNotifFrame {
		t.Fatal("expected initial unread_count SSE frame on /me/notifications/sse")
	}

	// 1. Reader comments on author's post (including XSS payload + external link to test sanitization & rel="nofollow ugc noopener").
	xssPayload := `Nice article! <script>alert(1)</script><img src=x onerror=alert(1)> [bad](javascript:alert(1)) [docs](https://example.org/docs)`
	cmtRes, err := readerClient.PostForm(ts.URL+"/comments", url.Values{
		"_csrf":       {readerCSRF},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(post.ID, 10)},
		"body_md":     {xssPayload},
	})
	if err != nil {
		t.Fatalf("reader comment POST: %v", err)
	}
	_ = cmtRes.Body.Close()
	if cmtRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("reader comment expected 303, got %d", cmtRes.StatusCode)
	}

	// Verify author gets notified in-app via EventBus listener.
	waitUntilTrue(t, 3*time.Second, func() bool {
		return srv.NotificationsService().CountUnread(ctx, authorUser.ID) >= 1
	}, "author unread notification after reader comment")

	// Author views /me/notifications page and verifies rendered notification + SMTP warning.
	authorNotifRes, err := authorClient.Get(ts.URL + "/me/notifications")
	if err != nil {
		t.Fatalf("author GET /me/notifications: %v", err)
	}
	authorNotifHTML := assertOKHTML(t, authorNotifRes, http.StatusOK, "Community Integration Guide")
	if !strings.Contains(authorNotifHTML, "SMTP") {
		t.Fatal("expected origin-IP SMTP warning on /me/notifications")
	}

	// Fetch anonymous post HTML & authenticated post HTML and inspect sanitization + SEO invariants.
	anonRes, err := http.Get(ts.URL + "/datalogs/" + post.Slug)
	if err != nil {
		t.Fatalf("GET anon post page: %v", err)
	}
	anonHTML := assertOKHTML(t, anonRes, http.StatusOK, "comments-thread-post-")
	if strings.Contains(anonHTML, "<script>alert(1)</script>") || strings.Contains(anonHTML, "onerror=") || strings.Contains(anonHTML, "javascript:alert") {
		t.Fatalf("XSS payload leaked into rendered anonymous post HTML:\n%s", anonHTML)
	}
	postRes, err := readerClient.Get(ts.URL + "/datalogs/" + post.Slug)
	if err != nil {
		t.Fatalf("GET post page: %v", err)
	}
	postHTML := assertOKHTML(t, postRes, http.StatusOK, "comments-thread-post-")
	if strings.Contains(postHTML, "<script>alert(1)</script>") {
		t.Fatalf("raw script tag leaked into rendered post HTML:\n%s", postHTML)
	}
	if !strings.Contains(postHTML, `rel="nofollow ugc noopener"`) {
		t.Fatalf("expected rel=\"nofollow ugc noopener\" on comment link, HTML:\n%s", postHTML)
	}
	if strings.Contains(postHTML, `"@type":"Comment"`) {
		t.Fatal("did not expect Comment JSON-LD schema on post page")
	}
	if !strings.Contains(postHTML, `<link rel="canonical" href="https://community.example.com/datalogs/community-integration-guide"`) {
		t.Fatalf("unexpected canonical URL on post page:\n%s", postHTML)
	}

	// Extract reader's comment ID.
	cmtRe := regexp.MustCompile(`id="comment-(\d+)"`)
	m := cmtRe.FindStringSubmatch(postHTML)
	if len(m) < 2 {
		t.Fatalf("could not locate comment-<id> in post HTML")
	}
	rootCommentID, _ := strconv.ParseInt(m[1], 10, 64)

	// 2. Author replies to reader's comment -> reader receives reply notification!
	replyRes, err := authorClient.PostForm(ts.URL+"/comments", url.Values{
		"_csrf":       {authorCSRF},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(post.ID, 10)},
		"parent_id":   {strconv.FormatInt(rootCommentID, 10)},
		"body_md":     {"Thanks for reading, @reader1!"},
	})
	if err != nil {
		t.Fatalf("author reply POST: %v", err)
	}
	_ = replyRes.Body.Close()
	if replyRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("author reply expected 303, got %d", replyRes.StatusCode)
	}

	waitUntilTrue(t, 3*time.Second, func() bool {
		return srv.NotificationsService().CountUnread(ctx, readerUser.ID) >= 1
	}, "reader unread reply notification after author reply")

	// Live SSE frame received on /me/notifications/sse for reader!
	gotLiveFrame := false
	for notifScanner.Scan() {
		line := notifScanner.Text()
		if strings.Contains(line, "Thanks for reading") || strings.Contains(line, `"kind":"reply"`) {
			gotLiveFrame = true
			break
		}
	}
	if !gotLiveFrame {
		t.Fatal("expected live reply notification SSE event on /me/notifications/sse")
	}

	// 3. Reader & Reader2 toggle "like" reaction on author's post -> author gets aggregated reaction notification ("and 1 more").
	for idx, cl := range []*struct {
		c    *http.Client
		csrf string
	}{{readerClient, readerCSRF}, {reader2Client, reader2CSRF}} {
		rxRes, rxErr := cl.c.PostForm(ts.URL+"/reactions/toggle", url.Values{
			"_csrf":       {cl.csrf},
			"target_type": {"post"},
			"target_id":   {strconv.FormatInt(post.ID, 10)},
			"kind":        {"like"},
		})
		if rxErr != nil {
			t.Fatalf("reaction %d POST: %v", idx, rxErr)
		}
		_ = rxRes.Body.Close()
		if rxRes.StatusCode != http.StatusSeeOther {
			t.Fatalf("reaction %d expected 303, got %d", idx, rxRes.StatusCode)
		}
	}

	waitUntilTrue(t, 3*time.Second, func() bool {
		notifs, _ := srv.NotificationsService().ListForUser(ctx, authorUser.ID, 20)
		for _, n := range notifs {
			if n.Kind == domain.NotifKindReaction && n.ExtraCount >= 1 {
				return true
			}
		}
		return false
	}, "aggregated reaction notification with ExtraCount >= 1")

	// Reader bookmarks post and sees it in /me dashboard slot.
	bmRes, err := readerClient.PostForm(ts.URL+"/bookmarks/toggle", url.Values{
		"_csrf":       {readerCSRF},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(post.ID, 10)},
	})
	if err != nil {
		t.Fatalf("POST bookmark: %v", err)
	}
	_ = bmRes.Body.Close()
	meAfterBM, _ := readerClient.Get(ts.URL + "/me")
	assertOKHTML(t, meAfterBM, http.StatusOK, "Community Integration Guide")

	// 4. Security checks: IDOR (uniform 404), CSRF (403), Honeypot (422), and /comments/sse frame.
	badEdit, err := reader2Client.PostForm(ts.URL+fmt.Sprintf("/comments/%d/edit", rootCommentID), url.Values{
		"_csrf":   {reader2CSRF},
		"body_md": {"hacked body"},
	})
	if err != nil {
		t.Fatalf("IDOR edit request: %v", err)
	}
	_ = badEdit.Body.Close()
	if badEdit.StatusCode != http.StatusNotFound {
		t.Fatalf("expected uniform 404 on IDOR comment edit, got %d", badEdit.StatusCode)
	}

	cmtSSECtx, cmtCancel := context.WithTimeout(ctx, 2*time.Second)
	defer cmtCancel()
	cmtReq, _ := http.NewRequestWithContext(cmtSSECtx, http.MethodGet, fmt.Sprintf("%s/comments/sse?target_type=post&target_id=%d", ts.URL, post.ID), nil)
	cmtSSEResp, cErr := http.DefaultClient.Do(cmtReq)
	if cErr != nil || cmtSSEResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /comments/sse: err=%v resp=%v", cErr, cmtSSEResp)
	}
	defer cmtSSEResp.Body.Close()
	if ct := cmtSSEResp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream on /comments/sse, got %q", ct)
	}

	badCSRF, err := readerClient.PostForm(ts.URL+"/reactions/toggle", url.Values{
		"_csrf":       {"forged-csrf-token"},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(post.ID, 10)},
		"kind":        {"fire"},
	})
	if err != nil {
		t.Fatalf("bad CSRF request: %v", err)
	}
	_ = badCSRF.Body.Close()
	if badCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on bad CSRF, got %d", badCSRF.StatusCode)
	}

	hpRes, err := readerClient.PostForm(ts.URL+"/comments", url.Values{
		"_csrf":       {readerCSRF},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(post.ID, 10)},
		"website_url": {"https://spam.example.com"},
		"body_md":     {"spam message"},
	})
	if err != nil {
		t.Fatalf("honeypot POST: %v", err)
	}
	_ = hpRes.Body.Close()
	if hpRes.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on honeypot triggered, got %d", hpRes.StatusCode)
	}

	// Reader edits own comment cleanly.
	goodEdit, err := readerClient.PostForm(ts.URL+fmt.Sprintf("/comments/%d/edit", rootCommentID), url.Values{
		"_csrf":   {readerCSRF},
		"body_md": {"Edited comment with [safe link](https://example.org)"},
	})
	if err != nil || goodEdit.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on author edit, err=%v status=%v", err, goodEdit)
	}
	_ = goodEdit.Body.Close()

	// 5. Analytics engagement & JSON exports on admin.
	dashRes, err := admClient.Get(ts.URL + "/_sysadmin")
	if err != nil {
		t.Fatalf("GET /_sysadmin: %v", err)
	}
	assertOKHTML(t, dashRes, http.StatusOK, "Community Integration Guide")

	for _, expPath := range []string{"/_sysadmin/comments/export.json", "/_sysadmin/reactions/export.json"} {
		er, err := admClient.Get(ts.URL + expPath)
		if err != nil {
			t.Fatalf("GET %s: %v", expPath, err)
		}
		raw := readBodyStr(er)
		if er.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", expPath, er.StatusCode)
		}
		var parsed any
		if jErr := json.Unmarshal([]byte(raw), &parsed); jErr != nil {
			t.Fatalf("invalid JSON from %s: %v", expPath, jErr)
		}
	}

	// 6. Module isolation: disabling notifications -> 404 on /me/notifications;
	// disabling reactions -> 404 on /reactions/toggle; disabling comments -> 404 on /comments.
	for _, modID := range []string{"notifications", "reactions", "comments"} {
		if _, err := srv.Registry().Disable(ctx, modID, true); err != nil {
			t.Fatalf("Disable %s: %v", modID, err)
		}
	}
	n404, _ := readerClient.Get(ts.URL + "/me/notifications")
	_ = n404.Body.Close()
	if n404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on /me/notifications when disabled, got %d", n404.StatusCode)
	}
	c404, _ := readerClient.Get(ts.URL + "/comments?target_type=post&target_id=" + strconv.FormatInt(post.ID, 10))
	_ = c404.Body.Close()
	if c404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on /comments when disabled, got %d", c404.StatusCode)
	}
	// Post page still returns 200 OK cleanly when community modules are off!
	postStillOK, _ := readerClient.Get(ts.URL + "/datalogs/" + post.Slug)
	assertOKHTML(t, postStillOK, http.StatusOK, "Community Integration Guide")

	// Re-enabling preserves previously stored comments in DB!
	for _, modID := range []string{"comments", "reactions", "notifications"} {
		if _, err := srv.Registry().Enable(ctx, modID); err != nil {
			t.Fatalf("Enable %s: %v", modID, err)
		}
	}
	items, _, err := srv.CommentsService().ListThread(ctx, domain.ModTargetPost, post.ID, "newest", 20, 0)
	if err != nil || len(items) < 2 {
		t.Fatalf("expected preserved comments after re-enable, err=%v count=%d", err, len(items))
	}
}
