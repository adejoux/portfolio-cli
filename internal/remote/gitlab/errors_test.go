package gitlab

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestErrorsAreTyped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
		case "/api/v4/broken":
			w.WriteHeader(http.StatusBadGateway)
		case "/api/v4/users":
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()
	client, err := NewWithHTTP(srv.URL, "token", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	err = client.restJSON(ctx, http.MethodGet, "/api/v4/unauthorized", nil, nil)
	if !IsUnauthorized(err) || IsTransient(err) {
		t.Fatalf("401: unauthorized=%v transient=%v err=%v", IsUnauthorized(err), IsTransient(err), err)
	}
	err = client.restJSON(ctx, http.MethodGet, "/api/v4/broken", nil, nil)
	if !IsTransient(err) || IsUnauthorized(err) {
		t.Fatalf("502: transient=%v err=%v", IsTransient(err), err)
	}
	_, err = client.ResolveUsers(ctx, []string{"ghost"})
	var notFound *NotFoundError
	if !errors.As(err, &notFound) || notFound.Kind != "user" || notFound.Name != "ghost" {
		t.Fatalf("missing user: %v", err)
	}
}

func TestResolveLabelSearchesBeyondTheFirstPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page == 1 {
			w.Header().Set("X-Next-Page", "2")
			labels := "["
			for i := 0; i < 100; i++ {
				if i > 0 {
					labels += ","
				}
				labels += fmt.Sprintf(`{"id":%d,"name":"api-%d"}`, i+1, i)
			}
			_, _ = w.Write([]byte(labels + "]"))
			return
		}
		_, _ = w.Write([]byte(`[{"id":500,"name":"api"}]`))
	}))
	defer srv.Close()
	client, err := NewWithHTTP(srv.URL, "token", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	ids, err := client.ResolveLabels(context.Background(), "project", "acme/api", []string{"api"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "gid://gitlab/ProjectLabel/500" {
		t.Fatalf("ids=%v", ids)
	}
}
