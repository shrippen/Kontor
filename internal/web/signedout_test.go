package web_test

import "testing"

// Going back after signing out asks for the password again.
func TestBackSignedOutInBrowser(t *testing.T) {
	demand(t)
	server := site(t)
	b := signedIn(t, server, "/bibliothek")
	b.wait(`document.readyState === "complete" && document.querySelector("form[action='/abmelden'] button")`)
	b.eval(`document.querySelector("form[action='/abmelden'] button").click()`)
	b.wait(`location.pathname === "/anmelden" && document.readyState === "complete"`)
	b.eval(`history.back()`)
	b.wait(`location.pathname === "/anmelden" && document.querySelector("input[name=passwort]") && history.length > 1 && !document.querySelector(".cover-wall")`)
}

// What was typed and not sent is still there after "back": pages the browser
// must not keep would lose it (#403).
func TestBackKeepsTypedInBrowser(t *testing.T) {
	demand(t)
	server := site(t)
	b := signedIn(t, server, "/wartung/regeln")
	b.wait(`document.readyState === "complete" && document.querySelector("main textarea")`)
	b.eval(`document.querySelector("main textarea").value = "half typed"`)
	b.eval(`fetch("/stand").then((r) => r.text()).then(() => { document.title = "asked" })`)
	b.wait(`document.title === "asked"`)
	b.eval(`location.href = "/verlauf"`)
	b.wait(`location.pathname === "/verlauf" && document.readyState === "complete"`)
	b.eval(`history.back()`)
	b.wait(`location.pathname === "/wartung/regeln" && document.querySelector("main textarea")?.value === "half typed"`)
}
