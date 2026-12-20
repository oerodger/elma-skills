import json
import sys
import gi

gi.require_version("Gtk", "3.0")
gi.require_version("WebKit2", "4.1")
from gi.repository import Gtk, WebKit2

site = "https://team.s-elma365.ru/"
context = WebKit2.WebContext.new_ephemeral()
manager = context.get_cookie_manager()
view = WebKit2.WebView.new_with_context(context)
window = Gtk.Window(title="elma-team · Вход в team.s-elma365.ru · Сессия будет сохранена в Secret Service")
window.set_default_size(920, 720)
window.add(view)
window.connect("destroy", Gtk.main_quit)
finished = False


def received(source, result, *_):
    global finished
    cookies = source.get_cookies_finish(result)
    session = {c.get_name(): c.get_value() for c in cookies
               if c.get_name() in ("token", "vtoken") and c.get_value()}
    if session and not finished:
        finished = True
        print(json.dumps(session), flush=True)
        Gtk.main_quit()


manager.connect("changed", lambda source: source.get_cookies(site, None, received, None))
view.load_uri(site + "_login")
window.show_all()
Gtk.main()
sys.exit(0 if finished else 1)
