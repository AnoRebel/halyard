//go:build linux && !gtk3 && !android

// Package glass lets a translucent window show what is behind it where the
// toolkit's own theme would cover it.
package glass

/*
#cgo pkg-config: gtk4
#include <stdlib.h>
#include <gtk/gtk.h>

static void clear_window(const char *rule) {
	GdkDisplay *display = gdk_display_get_default();
	if (display == NULL) return;
	GtkCssProvider *css = gtk_css_provider_new();
	gtk_css_provider_load_from_string(css, rule);
	gtk_style_context_add_provider_for_display(display, GTK_STYLE_PROVIDER(css), GTK_STYLE_PROVIDER_PRIORITY_USER + 1);
	g_object_unref(css);
}
*/
import "C"

import "unsafe"

// Clear keeps a translucent window's own background transparent, and asks
// the compositor to blur what is behind it. Wails (3.2) clears it too, but
// below the user's ~/.config/gtk-4.0/gtk.css, so a theme that colours
// windows would show instead of the desktop.
//
// GTK (4.24 and later) sends the blur request from backdrop-filter, where
// the compositor has ext-background-effect; the compositor decides how
// strong it is, not the radius here. Older GTK ignores the property. Call it
// on the main thread once GTK runs.
func Clear(blur bool) {
	rule := "window.wails-transparent { background: transparent; }"
	if blur {
		rule += " window.wails-transparent { backdrop-filter: blur(20px); }" // its own rule: a GTK that can't parse it keeps the first
	}
	c := C.CString(rule)
	defer C.free(unsafe.Pointer(c))
	C.clear_window(c)
}
