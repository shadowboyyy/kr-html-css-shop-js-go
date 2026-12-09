package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed *.html css images js sitemap.xml cart.tmpl
var files embed.FS

const maxQuantity = 99

type product struct {
	ID        int
	Name      string
	Price     int
	PriceText string
	Image     string
	Alt       string
	Category  string
}

type cartLine struct {
	product
	Quantity int
	Subtotal int
}

type cartView struct {
	Lines       []cartLine
	Total       int
	MaxQuantity int
}

type shop struct {
	products []product
	mu       sync.Mutex
	carts    map[string]map[int]int
}

func newShop() (*shop, error) {
	account, err := files.ReadFile("account.html")
	if err != nil {
		return nil, err
	}
	// Цены уже есть в данных каталога, которые использует личный кабинет.
	_, data, found := strings.Cut(string(account), `<script type="application/json" id="products-data">`)
	if !found {
		return nil, fmt.Errorf("не найдены данные товаров")
	}
	data, _, _ = strings.Cut(data, "</script>")
	s := &shop{carts: make(map[string]map[int]int)}
	if err := json.Unmarshal([]byte(data), &s.products); err != nil {
		return nil, err
	}
	if len(s.products) == 0 {
		return nil, fmt.Errorf("каталог товаров пуст")
	}
	return s, nil
}

func (s *shop) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cart", s.showCart)
	mux.HandleFunc("POST /cart", s.changeCart)
	static := http.FileServer(http.FS(files))
	for _, prefix := range []string{"/css/", "/images/", "/js/", "/sitemap.xml"} {
		mux.Handle("GET "+prefix, static)
	}

	const cartLink = `<a class="header-action" href="/cart" aria-label="Корзина" title="Корзина"><svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2 3h3l3 12h11l3-9H6"/><circle cx="9" cy="20" r="1"/><circle cx="18" cy="20" r="1"/></svg></a>`
	const addForm = `<form action="/cart" method="post" class="product-card__button"><button class="button button--ghost button--small" type="submit" name="add" value="%d" %s>В корзину</button></form>`
	replacements := []string{"<!-- go:cart-link -->", cartLink,
		"<!-- go:cart-add-product -->", fmt.Sprintf(addForm, s.products[0].ID, `data-pp="cart-add"`)}
	for _, product := range s.products {
		label := template.HTMLEscapeString("В корзину: " + product.Name)
		replacements = append(replacements, fmt.Sprintf("<!-- go:cart-add-%d -->", product.ID),
			fmt.Sprintf(addForm, product.ID, `aria-label="`+label+`"`))
	}
	replacer := strings.NewReplacer(replacements...)
	pages, _ := fs.Glob(files, "*.html")
	for _, page := range pages {
		content, _ := files.ReadFile(page)
		html := replacer.Replace(string(content))
		serve := func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, page, time.Time{}, strings.NewReader(html))
		}
		mux.HandleFunc("GET /"+page, serve)
		if page == "index.html" {
			mux.HandleFunc("GET /{$}", serve)
		}
	}
	return http.NewCrossOriginProtection().Handler(mux)
}

func money(value int) string {
	digits := strconv.Itoa(value)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + " " + digits[i:]
	}
	return digits + " ₽"
}

var cartTemplate = template.Must(template.New("cart.tmpl").Funcs(template.FuncMap{"money": money}).ParseFS(files, "cart.tmpl"))

func (s *shop) showCart(w http.ResponseWriter, r *http.Request) {
	view := cartView{MaxQuantity: maxQuantity}
	if cookie, err := r.Cookie("nether-cart"); err == nil {
		s.mu.Lock()
		cart := s.carts[cookie.Value]
		for _, product := range s.products {
			quantity := cart[product.ID]
			if quantity == 0 {
				continue
			}
			subtotal := product.Price * quantity
			view.Lines = append(view.Lines, cartLine{product, quantity, subtotal})
			view.Total += subtotal
		}
		s.mu.Unlock()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := cartTemplate.Execute(w, view); err != nil {
		log.Print(err)
	}
}

func (s *shop) changeCart(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Не удалось прочитать форму", http.StatusBadRequest)
		return
	}

	// Сначала проверяем весь набор изменений, затем применяем его целиком.
	changes := make(map[int]int)
	validProduct := func(raw string) (int, bool) {
		for _, product := range s.products {
			if raw == strconv.Itoa(product.ID) {
				return product.ID, true
			}
		}
		return 0, false
	}
	setQuantity := func(rawID, rawQty string) bool {
		id, ok := validProduct(rawID)
		qty, err := strconv.Atoi(rawQty)
		if !ok || err != nil || qty < 0 || qty > maxQuantity {
			return false
		}
		changes[id] = qty
		return true
	}
	for key, values := range r.PostForm {
		if rawID, ok := strings.CutPrefix(key, "qty-"); ok {
			if len(values) != 1 || !setQuantity(rawID, values[0]) {
				http.Error(w, "Проверьте товар и количество (0–99)", http.StatusBadRequest)
				return
			}
		}
	}
	if rawID := r.PostForm.Get("product"); rawID != "" {
		qty := r.PostForm.Get("quantity")
		if r.PostForm.Has("remove") {
			qty = "0"
		}
		if !setQuantity(rawID, qty) {
			http.Error(w, "Проверьте товар и количество (0–99)", http.StatusBadRequest)
			return
		}
	}
	if id := r.PostForm.Get("delete"); id != "" && !setQuantity(id, "0") {
		http.Error(w, "Товар не найден", http.StatusBadRequest)
		return
	}
	addID, add := validProduct(r.PostForm.Get("add"))
	if (r.PostForm.Has("add") && !add) || (!add && len(changes) == 0) {
		http.Error(w, "Товар не найден", http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	var cart map[int]int
	if cookie, err := r.Cookie("nether-cart"); err == nil {
		cart = s.carts[cookie.Value]
	}
	if cart == nil {
		id := rand.Text()
		cart = make(map[int]int)
		s.carts[id] = cart
		http.SetCookie(w, &http.Cookie{Name: "nether-cart", Value: id, Path: "/cart",
			HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
	}
	if add {
		changes[addID] = min(cart[addID]+1, maxQuantity)
	}
	for id, quantity := range changes {
		if quantity == 0 {
			delete(cart, id)
		} else {
			cart[id] = quantity
		}
	}
	s.mu.Unlock()
	if r.Header.Get("Accept") == "application/json" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/cart", http.StatusSeeOther)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "адрес HTTP-сервера")
	flag.Parse()
	shop, err := newShop()
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr:              *addr,
		Handler:           shop.handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("Nether: http://%s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
