package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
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

	const cartLink = `<li class="site-nav__item"><a class="site-nav__link" href="/cart">Корзина</a></li>`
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

var cartTemplate = template.Must(template.ParseFS(files, "cart.tmpl"))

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

	// Цена берётся из каталога. Форма передаёт только товар и количество.
	add := r.PostForm.Get("add")
	id, _ := strconv.Atoi(r.PostForm.Get("product"))
	quantity := 0
	if add != "" {
		id, _ = strconv.Atoi(add)
	} else if !r.PostForm.Has("remove") {
		var err error
		quantity, err = strconv.Atoi(r.PostForm.Get("quantity"))
		if err != nil || quantity < 0 || quantity > maxQuantity {
			http.Error(w, "Укажите количество от 0 до 99", http.StatusBadRequest)
			return
		}
	}
	found := false
	for _, product := range s.products {
		if product.ID == id {
			found = true
			break
		}
	}
	if !found {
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
	if add != "" {
		quantity = min(cart[id]+1, maxQuantity)
	}
	if quantity == 0 {
		delete(cart, id)
	} else {
		cart[id] = quantity
	}
	s.mu.Unlock()
	http.Redirect(w, r, "/cart", http.StatusSeeOther)
}

func main() {
	shop, err := newShop()
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           shop.handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("Nether: http://%s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
