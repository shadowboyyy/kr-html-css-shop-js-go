package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCart(t *testing.T) {
	s, err := newShop()
	if err != nil {
		t.Fatal(err)
	}
	handler := s.handler()
	var cookie *http.Cookie
	request := func(method, path, form string, wantStatus int, wantText string) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != wantStatus || !strings.Contains(w.Body.String(), wantText) {
			t.Fatalf("%s %s (%q): expected %d and %q, got %d and %s", method, path, form, wantStatus, wantText, w.Code, w.Body.String())
		}
		if cookies := w.Result().Cookies(); len(cookies) != 0 {
			cookie = cookies[0]
		}
	}

	request("GET", "/catalog.html", "", 200, `name="add" value="1"`)
	request("GET", "/cart", "", 200, "Корзина пуста")
	request("POST", "/cart", "add=1&price=1", 303, "")
	request("POST", "/cart", "add=3", 303, "")
	request("POST", "/cart", "product=1&quantity=2", 303, "")
	request("POST", "/cart", "product=1&quantity=100", 400, "")
	request("POST", "/cart", "add=100", 400, "")
	request("GET", "/cart", "", 200, money(166970))
	request("POST", "/cart", "qty-1=3&qty-3=2", 303, "")
	request("POST", "/cart", "qty-1=99&qty-3=100", 400, "")
	request("GET", "/cart", "", 200, money(253950))
	request("POST", "/cart", "qty-1=3&qty-3=1&delete=1", 303, "")
	request("GET", "/cart", "", 200, money(6990))
	cookie = nil
	request("GET", "/cart", "", 200, "Корзина пуста")
}
