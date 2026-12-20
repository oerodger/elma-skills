import AppKit
import WebKit

final class Login: NSObject, NSWindowDelegate, WKHTTPCookieStoreObserver {
    let store = WKWebsiteDataStore.nonPersistent()
    let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 920, height: 720),
                          styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
    func start() {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = store
        let browser = WKWebView(frame: window.contentView!.bounds, configuration: config)
        browser.autoresizingMask = [.width, .height]
        window.contentView = browser
        window.delegate = self
        window.title = "elma-team · Вход в team.s-elma365.ru · Сессия будет сохранена в Keychain"
        window.center()
        window.makeKeyAndOrderFront(nil)
        store.httpCookieStore.add(self)
        browser.load(URLRequest(url: URL(string: "https://team.s-elma365.ru/_login")!))
    }

    func windowWillClose(_ notification: Notification) { exit(1) }

    func cookiesDidChange(in cookieStore: WKHTTPCookieStore) {
        cookieStore.getAllCookies { cookies in
            var result: [String: String] = [:]
            for c in cookies where ["token","vtoken"].contains(c.name) && !c.value.isEmpty
                && ["team.s-elma365.ru",".team.s-elma365.ru",".s-elma365.ru"].contains(c.domain)
                && c.path == "/" && (c.expiresDate ?? .distantFuture) > Date() {
                result[c.name] = c.value
            }
            if !result.isEmpty, let data = try? JSONSerialization.data(withJSONObject: result) {
                FileHandle.standardOutput.write(data)
                exit(0)
            }
        }
    }
}

let app = NSApplication.shared
app.setActivationPolicy(.regular)
let login = Login()
login.start()
app.activate(ignoringOtherApps: true)
app.run()
