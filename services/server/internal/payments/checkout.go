package payments

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// checkoutHTML renders Razorpay's standard Checkout for an already-created
// order. It uses redirect:true + callback_url so redirect-based methods
// (netbanking/UPI) reliably complete instead of being abandoned when the page
// reloads. The wallet is credited server-side by the signed payment.captured
// webhook; the callback page is just the user's return UX (it deep-links back
// into the app). Only the publishable key_id + order_id (non-secret) reach the
// page; the secret never leaves the server.
//
//	GET /checkout?order_id=...&amount=...
const checkoutHTML = `<!doctype html>
<html><head><meta name="viewport" content="width=device-width, initial-scale=1"/>
<title>Add money</title>
<style>body{font-family:-apple-system,system-ui,sans-serif;background:#0F1633;color:#fff;
display:flex;align-items:center;justify-content:center;height:100vh;margin:0}
.box{text-align:center}</style></head>
<body><div class="box"><p>Opening secure checkout...</p></div>
<script src="https://checkout.razorpay.com/v1/checkout.js"></script>
<script>
var opts = {
  key: %s,
  order_id: %s,
  amount: %s,
  currency: "INR",
  name: "Hear Me Out",
  description: "Wallet top-up",
  theme: { color: "#5BC0BE" },
  redirect: true,
  callback_url: %s
};
try { new Razorpay(opts).open(); }
catch (e) { document.body.innerHTML = "<div class='box'><p>Checkout failed to load.</p></div>"; }
</script></body></html>`

// doneHTML is shown after Razorpay redirects back post-payment. It deep-links
// into the app (the in-app browser closes on the hearmeout:// scheme) and shows
// a friendly message on desktop.
const doneHTML = `<!doctype html>
<html><head><meta name="viewport" content="width=device-width, initial-scale=1"/>
<title>Payment received</title>
<style>body{font-family:-apple-system,system-ui,sans-serif;background:#0F1633;color:#fff;
display:flex;align-items:center;justify-content:center;height:100vh;margin:0;text-align:center}
a{color:#5BC0BE}</style></head>
<body><div><h2>Payment received</h2>
<p>Your wallet will update in a moment.</p>
<p><a href="hearmeout://wallet?status=done">Return to the app</a></p></div>
<script>setTimeout(function(){ window.location.href = "hearmeout://wallet?status=done"; }, 500);</script>
</body></html>`

// Checkout serves the hosted checkout page.
func (h *Handler) Checkout(w http.ResponseWriter, r *http.Request) {
	if h.client == nil {
		http.Error(w, "payments not configured", http.StatusServiceUnavailable)
		return
	}
	orderID := r.URL.Query().Get("order_id")
	amount := r.URL.Query().Get("amount")
	if orderID == "" || !digitsOnly(amount) {
		http.Error(w, "order_id and numeric amount required", http.StatusBadRequest)
		return
	}
	keyJS, _ := json.Marshal(h.client.KeyID())
	orderJS, _ := json.Marshal(orderID)
	cbJS, _ := json.Marshal(baseURL(r) + "/checkout/done")

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Frame-Options", "DENY")
	_, _ = fmt.Fprintf(w, checkoutHTML, keyJS, orderJS, amount, cbJS)
}

// CheckoutDone renders the post-payment return page (Razorpay redirects the
// browser here via callback_url). No verification needed — the wallet credit is
// authoritative via the signed webhook; this page is only the return UX.
func (h *Handler) CheckoutDone(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, doneHTML)
}

// baseURL reconstructs the externally-visible origin of this request, honouring
// a reverse proxy / tunnel's X-Forwarded-Proto.
func baseURL(r *http.Request) string {
	scheme := r.Header.Get("X-Forwarded-Proto")
	if scheme == "" {
		if r.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	return scheme + "://" + r.Host
}

// digitsOnly reports whether s is a non-empty run of ASCII digits.
func digitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
