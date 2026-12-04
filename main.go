package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/PuerkitoBio/goquery"
	"log"
	"net/http"
	"strings"
	"time"
)

type Asset struct {
	Name   string `json:"name"`
	Price  string `json:"price"`
	Change string `json:"change"`
}

type All struct {
	Time        time.Time                   `json:"time"`
	Status      string                      `json:"status"`
	PrimeAssets map[string]Asset            `json:"prime_assets"`
	Others      map[string]Asset            `json:"others"`
	Main        map[string]Asset            `json:"main"`
	ByTitle     map[string]map[string]Asset `json:"by_title"` // scrape all table -
}

func getDovizResponse(ctx context.Context) (*http.Response, error) {

	url := "https://canlidoviz.com/"
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("Request error to canlidoviz.com! %w", err) // Better Error handling
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/108.0.0.0 Safari/537.36 OPR/94.0.0.0")

	response, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		return nil, fmt.Errorf("fetch error from canlidoviz.com: %w", err) // Removed nil pointer
	}
	return response, ctx.Err()

}

func extractRowAsset(row *goquery.Selection) (Asset, bool) {
	name := strings.TrimSpace(row.Find(".table-name").First().Text())
	if name == "" {
		name = strings.TrimSpace(row.Find(".table-code").First().Text())
	}

	price := strings.TrimSpace(row.Find(".table-price, span[dt='amount']").First().Text())
	change := strings.TrimSpace(row.Find("span[dt='change']").First().Text())

	if name == "" && price == "" && change == "" {
		return Asset{}, false
	}

	return Asset{
		Name:   name,
		Price:  price,
		Change: change,
	}, true
}

func parseAllTitledTables(doc *goquery.Document) map[string]map[string]Asset {
	byTitle := make(map[string]map[string]Asset)

	doc.Find(".table-title").Each(func(_ int, titleSel *goquery.Selection) {
		title := strings.TrimSpace(titleSel.Text())
		if title == "" {
			return
		}

		var table *goquery.Selection
		head := titleSel.Closest(".home-currency-section-head")
		if head.Length() > 0 {
			table = head.NextAllFiltered("table").First()
			if table.Length() == 0 {
				table = head.Parent().Find("table").First()
			}
		} else {
			table = titleSel.Parent().NextAllFiltered("table").First()
		}

		if table == nil || table.Length() == 0 {
			return
		}

		items := make(map[string]Asset)
		table.Find("tbody tr, tr").Each(func(_ int, row *goquery.Selection) {
			if asset, ok := extractRowAsset(row); ok && asset.Name != "" {
				items[asset.Name] = asset
			}
		})

		if len(items) > 0 {
			byTitle[title] = items
		}
	})

	return byTitle
}

func handlerFunc(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var all All // defining initial struct ..
	all.PrimeAssets = make(map[string]Asset)
	all.Others = make(map[string]Asset)
	all.Main = make(map[string]Asset)
	all.ByTitle = make(map[string]map[string]Asset)
	// context for 3rd party url timeout
	ctx, cancel := context.WithTimeout(context.Background(), 3000*time.Millisecond)
	defer cancel()

	response, err := getDovizResponse(ctx)
	if err != nil {
		log.Println(err)
		http.Error(w, "Failed to fetch upstream data", http.StatusBadGateway) // Better error handling ..
	}
	defer response.Body.Close()

	doc, err := goquery.NewDocumentFromReader(response.Body)
	if err != nil {
		log.Println(err)
		http.Error(w, "Failed to parse HTML", http.StatusInternalServerError) // Better error handling //
	}
	// Wide Main Asset Added (Petrol)
	doc.Find(".wide-currency-name").Each(func(_ int, nameSel *goquery.Selection) {
		card := nameSel.Parent()
		name := strings.TrimSpace(nameSel.Text())

		priceSel := card.Find("span[dt='amount']")
		price := strings.TrimSpace(priceSel.First().Text())

		changeSel := card.Find("span[dt='change']")
		change := strings.TrimSpace(changeSel.First().Text())

		if name != "" {
			all.Main[name] = Asset{
				Name:   name,
				Price:  price,
				Change: change,
			}
		}
	})

	// All titled table mapped ...
	all.ByTitle = parseAllTitledTables(doc)

	// Populate all tables data ..
	for title, items := range all.ByTitle {
		switch title {
		case "Altın Fiyatları", "Döviz Kurları": // Prime Asset Table assigned ..
			for k, v := range items {
				all.PrimeAssets[k] = v
			}
		default: // All other tables mapped to Others
			for k, v := range items {
				all.Others[k] = v
			}

		}
	}

	time := time.Now()
	all.Time = time
	all.Status = response.Status
	if err := json.NewEncoder(w).Encode(all); err != nil {
		http.Error(w, "Failed to encode response", http.StatusInternalServerError)
	}
}

func main() {
	http.HandleFunc("/", handlerFunc)
	log.Println("Server started on port :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
