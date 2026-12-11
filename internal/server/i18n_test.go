package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProblemTitleTranslatedDetailKept(t *testing.T) {
	prev := uiLang
	defer func() { uiLang = prev }()
	uiLang = "ja"

	rec := httptest.NewRecorder()
	writeProblem(rec, http.StatusNotFound, http.StatusText(http.StatusNotFound), "select an existing session")

	body := decodeProblem(t, rec)
	if body["title"] != "見つかりません" {
		t.Fatalf("title = %v, want the Japanese 404 title", body["title"])
	}
	if body["detail"] != "select an existing session" {
		t.Fatalf("detail = %v, want the original detail", body["detail"])
	}
}

func TestProblemTitleTranslatesCommonStatusWithCustomTitle(t *testing.T) {
	prev := uiLang
	defer func() { uiLang = prev }()
	uiLang = "ja"

	rec := httptest.NewRecorder()
	writeProblem(rec, http.StatusUnauthorized, "unauthorized", "a valid bearer token is required")

	body := decodeProblem(t, rec)
	if body["title"] != "認証が必要です" {
		t.Fatalf("title = %v, want the Japanese 401 title", body["title"])
	}
	if body["detail"] != "a valid bearer token is required" {
		t.Fatalf("detail = %v, want the original detail", body["detail"])
	}
}

func TestProblemTitleKeepsCustomTitleOutsideCommonStatuses(t *testing.T) {
	prev := uiLang
	defer func() { uiLang = prev }()
	uiLang = "ja"

	rec := httptest.NewRecorder()
	writeProblem(rec, http.StatusBadGateway, "github pr failed", "exit status 1")

	body := decodeProblem(t, rec)
	if body["title"] != "github pr failed" {
		t.Fatalf("title = %v, want the handler title", body["title"])
	}
}

func TestProblemTitleEnglishUnchanged(t *testing.T) {
	prev := uiLang
	defer func() { uiLang = prev }()
	uiLang = "en"

	rec := httptest.NewRecorder()
	writeProblem(rec, http.StatusServiceUnavailable, http.StatusText(http.StatusServiceUnavailable), "busy")

	body := decodeProblem(t, rec)
	if body["title"] != "Service Unavailable" {
		t.Fatalf("title = %v, want the standard English title", body["title"])
	}
}
