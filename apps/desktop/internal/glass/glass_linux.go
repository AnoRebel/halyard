//go:build linux && !gtk3

// Package glass lets a translucent window show what is behind it where the
// toolkit's own theme would cover it.
package glass

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

static void clear_window(void) {
	GdkDisplay *display = gdk_display_get_default();
	if (display == NULL) return;
	GtkCssProvider *css = gtk_css_provider_new();
	gtk_css_provider_load_from_string(css, "window.wails-transparent { background: transparent; }");
	gtk_style_context_add_provider_for_display(display, GTK_STYLE_PROVIDER(css), GTK_STYLE_PROVIDER_PRIORITY_USER + 1);
	g_object_unref(css);
}
*/
import "C"

// Clear keeps a translucent window's own background transparent. Wails (3.2)
// says so too, but below the user's ~/.config/gtk-4.0/gtk.css, so a theme
// that colours windows would show instead of the desktop. Call it on the
// main thread once GTK runs.
func Clear() { C.clear_window() }
