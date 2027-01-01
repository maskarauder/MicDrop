// SPDX-License-Identifier: MPL-2.0
#if defined(__linux__) && defined(__x86_64__)

#define _GNU_SOURCE
#include <dlfcn.h>
#include <math.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "gtk_linux.h"
#include "_cgo_export.h"

// Minimal GTK3 / GDK3 / GLib / GObject / GIO / Cairo ABI declarations loaded via dlopen
// so micdrop-host retains zero DT_NEEDED GUI library dependencies on headless Linux servers.
typedef int gboolean;
typedef int gint;
typedef unsigned int guint;
typedef int32_t gint32;
typedef uint32_t guint32;
typedef unsigned long gulong;
typedef unsigned long GType;
typedef void* gpointer;
typedef void (*GCallback)(void);
typedef void (*GClosureNotify)(gpointer data, void* closure);
typedef void (*GWeakNotify)(gpointer data, gpointer where_the_object_was);
typedef gboolean (*GSourceFunc)(gpointer user_data);
typedef void (*GDBusSignalCallback)(void* connection, const char* sender_name,
                                    const char* object_path, const char* interface_name,
                                    const char* signal_name, void* parameters,
                                    gpointer user_data);

typedef struct _GError {
  guint32 domain;
  gint code;
  char* message;
} GError;

typedef struct _GList {
  gpointer data;
  struct _GList* next;
  struct _GList* prev;
} GList;

typedef struct _GtkAllocation {
  int x;
  int y;
  int width;
  int height;
} GtkAllocation;

typedef struct _GtkTreeIter {
  gint stamp;
  gpointer user_data;
  gpointer user_data2;
  gpointer user_data3;
} GtkTreeIter;

typedef struct _GtkTextIter {
  gpointer dummy1;
  gpointer dummy2;
  gint dummy3;
  gint dummy4;
  gint dummy5;
  gint dummy6;
  gint dummy7;
  gint dummy8;
  gpointer dummy9;
  gpointer dummy10;
  gint dummy11;
  gint dummy12;
  gint dummy13;
  gpointer dummy14;
} GtkTextIter;

enum {
  MD_PHONE_EDITOR_PAGE = 4,
  MD_GTK_WINDOW_TOPLEVEL = 0,
  MD_GTK_WIN_POS_CENTER = 1,
  MD_GTK_POLICY_AUTOMATIC = 1,
  MD_GTK_POLICY_NEVER = 2,
  MD_GTK_POLICY_EXTERNAL = 3,
  MD_GTK_WRAP_WORD_CHAR = 3,
  MD_GTK_SELECTION_SINGLE = 1,
  MD_GTK_MESSAGE_INFO = 0,
  MD_GTK_MESSAGE_WARNING = 1,
  MD_GTK_MESSAGE_QUESTION = 2,
  MD_GTK_MESSAGE_ERROR = 3,
  MD_GTK_BUTTONS_NONE = 0,
  MD_GTK_BUTTONS_OK = 1,
  MD_GTK_RESPONSE_ACCEPT = -3,
  MD_GTK_RESPONSE_OK = -5,
  MD_GTK_RESPONSE_CANCEL = -6,
  MD_GTK_FILE_CHOOSER_ACTION_OPEN = 0,
  MD_GTK_STYLE_PROVIDER_PRIORITY_APPLICATION = 600,
  MD_PANGO_WRAP_WORD_CHAR = 2,
  MD_PANGO_ELLIPSIZE_END = 3,
  MD_CAIRO_FORMAT_ARGB32 = 0,
  MD_CAIRO_FILTER_NEAREST = 3,
  MD_G_TYPE_STRING = 64,
  MD_G_SIGNAL_MATCH_FUNC = 8,
  MD_G_SIGNAL_MATCH_DATA = 16,
  MD_G_BUS_TYPE_SESSION = 2,
  MD_G_DBUS_CALL_FLAGS_NONE = 0,
  MD_G_DBUS_CALL_FLAGS_NO_AUTO_START = 1,
  MD_G_DBUS_CONN_FLAGS_SESSION_CLIENT = 9,
  MD_G_LOG_LEVEL_CRITICAL = 8,
  MD_APP_INDICATOR_CATEGORY_APPLICATION_STATUS = 0,
  MD_APP_INDICATOR_STATUS_ACTIVE = 1,
};

typedef void (*GDestroyNotify)(gpointer data);
typedef void (*MdLogFunc)(const char* log_domain, int log_level, const char* message, gpointer user_data);
typedef int (*MdLogWriterFunc)(int log_level, const void* fields, size_t n_fields, gpointer user_data);

typedef struct {
  int loaded;
  void* glib;
  void* gobject;
  void* gio;
  void* cairo;
  void* gdk;
  void* gtk;
  void* indicator_lib;

  // GLib
  void (*g_free)(gpointer mem);
  void (*g_error_free)(GError* error);
  void (*g_list_free)(GList* list);
  void (*g_set_prgname)(const char* prgname);
  void (*g_set_application_name)(const char* application_name);
  guint (*g_timeout_add)(guint interval, GSourceFunc function, gpointer data);
  guint (*g_idle_add)(GSourceFunc function, gpointer data);
  gboolean (*g_source_remove)(guint tag);
  char* (*g_filename_to_uri)(const char* filename, const char* hostname, GError** error);
  void* (*g_variant_new)(const char* format_string, ...);
  void (*g_variant_unref)(void* value);
  void (*g_variant_get)(void* value, const char* format_string, ...);
  gboolean (*g_variant_get_boolean)(void* value);
  gboolean (*g_variant_is_of_type)(void* value, const void* type);
  const void* (*g_variant_type_checked_)(const char* type_string);
  MdLogFunc (*g_log_set_default_handler)(MdLogFunc log_func, gpointer user_data);
  void (*g_log_default_handler)(const char* log_domain, int log_level, const char* message, gpointer unused_data);
  void (*g_log_set_writer_func)(MdLogWriterFunc func, gpointer user_data, GDestroyNotify user_data_free);
  int (*g_log_writer_default)(int log_level, const void* fields, size_t n_fields, gpointer user_data);

  // GObject
  gulong (*g_signal_connect_data)(gpointer instance, const char* detailed_signal, GCallback c_handler,
                                  gpointer data, GClosureNotify destroy_data, int connect_flags);
  guint (*g_signal_handlers_disconnect_matched)(gpointer instance, int mask, guint signal_id,
                                                guint32 detail, void* closure, gpointer func, gpointer data);
  void (*g_object_set)(gpointer object, const char* first_property_name, ...);
  void (*g_object_get)(gpointer object, const char* first_property_name, ...);
  gpointer (*g_object_ref_sink)(gpointer object);
  void (*g_object_set_data_full)(gpointer object, const char* key, gpointer data, GDestroyNotify destroy);
  void (*g_object_unref)(gpointer object);
  void (*g_object_weak_ref)(gpointer object, GWeakNotify notify, gpointer data);

  // GIO
  gboolean (*g_app_info_launch_default_for_uri)(const char* uri, void* context, GError** error);
  void* (*g_bus_get_sync)(int bus_type, void* cancellable, GError** error);
  void* (*g_dbus_connection_new_for_address_sync)(const char* address, int flags, void* observer,
                                                  void* cancellable, GError** error);
  gboolean (*g_dbus_connection_close_sync)(void* connection, void* cancellable, GError** error);
  void (*g_dbus_connection_call)(void* connection, const char* bus_name, const char* object_path,
                                 const char* interface_name, const char* method_name, void* parameters,
                                 const void* reply_type, int flags, gint timeout_msec,
                                 void* cancellable, void* callback, gpointer user_data);
  void* (*g_dbus_connection_call_sync)(void* connection, const char* bus_name, const char* object_path,
                                       const char* interface_name, const char* method_name, void* parameters,
                                       const void* reply_type, int flags, gint timeout_msec,
                                       void* cancellable, GError** error);
  guint (*g_dbus_connection_signal_subscribe)(void* connection, const char* sender,
                                              const char* interface_name, const char* member,
                                              const char* object_path, const char* arg0, int flags,
                                              GDBusSignalCallback callback, gpointer user_data,
                                              GClosureNotify user_data_free_func);
  void (*g_dbus_connection_signal_unsubscribe)(void* connection, guint subscription_id);

  // Cairo
  void* (*cairo_image_surface_create)(int format, int width, int height);
  unsigned char* (*cairo_image_surface_get_data)(void* surface);
  int (*cairo_image_surface_get_stride)(void* surface);
  void (*cairo_surface_flush)(void* surface);
  void (*cairo_surface_mark_dirty)(void* surface);
  void (*cairo_surface_destroy)(void* surface);
  int (*cairo_surface_write_to_png)(void* surface, const char* filename);
  void* (*cairo_create)(void* target);
  void (*cairo_destroy)(void* cr);
  void (*cairo_save)(void* cr);
  void (*cairo_restore)(void* cr);
  void (*cairo_translate)(void* cr, double tx, double ty);
  void (*cairo_scale)(void* cr, double sx, double sy);
  void (*cairo_set_source_rgb)(void* cr, double r, double g, double b);
  void (*cairo_set_source_rgba)(void* cr, double r, double g, double b, double a);
  void (*cairo_set_source_surface)(void* cr, void* surface, double x, double y);
  void* (*cairo_get_source)(void* cr);
  void (*cairo_pattern_set_filter)(void* pattern, int filter);
  void (*cairo_set_line_width)(void* cr, double width);
  void (*cairo_set_line_cap)(void* cr, int line_cap);
  void (*cairo_set_line_join)(void* cr, int line_join);
  void (*cairo_move_to)(void* cr, double x, double y);
  void (*cairo_line_to)(void* cr, double x, double y);
  void (*cairo_new_sub_path)(void* cr);
  void (*cairo_arc)(void* cr, double xc, double yc, double radius, double angle1, double angle2);
  void (*cairo_close_path)(void* cr);
  void (*cairo_rectangle)(void* cr, double x, double y, double width, double height);
  void (*cairo_fill)(void* cr);
  void (*cairo_fill_preserve)(void* cr);
  void (*cairo_stroke)(void* cr);
  void (*cairo_paint)(void* cr);

  // GDK3
  void* (*gdk_screen_get_default)(void);
  void* (*gdk_atom_intern_static_string)(const char* atom_name);

  // GTK3
  gboolean (*gtk_init_check)(int* argc, char*** argv);
  void (*gtk_main)(void);
  void (*gtk_main_quit)(void);
  gboolean (*gtk_events_pending)(void);
  gboolean (*gtk_main_iteration_do)(gboolean blocking);

  void* (*gtk_settings_get_default)(void);
  void* (*gtk_css_provider_new)(void);
  gboolean (*gtk_css_provider_load_from_data)(void* provider, const char* data, long length, GError** error);
  void (*gtk_style_context_add_provider_for_screen)(void* screen, void* provider, guint priority);
  void* (*gtk_widget_get_style_context)(void* widget);
  void (*gtk_style_context_add_class)(void* context, const char* class_name);
  void (*gtk_style_context_remove_class)(void* context, const char* class_name);

  void* (*gtk_window_new)(int type);
  void (*gtk_window_set_title)(void* window, const char* title);
  void (*gtk_window_set_default_size)(void* window, gint width, gint height);
  void (*gtk_window_set_position)(void* window, int position);
  void (*gtk_window_set_default_icon_name)(const char* name);
  void (*gtk_window_present)(void* window);
  void (*gtk_window_iconify)(void* window);
  void (*gtk_window_deiconify)(void* window);
  void (*gtk_window_set_transient_for)(void* window, void* parent);
  void (*gtk_window_set_modal)(void* window, gboolean modal);

  void (*gtk_widget_show)(void* widget);
  void (*gtk_widget_show_all)(void* widget);
  void (*gtk_widget_hide)(void* widget);
  void (*gtk_widget_set_visible)(void* widget, gboolean visible);
  gboolean (*gtk_widget_get_visible)(void* widget);
  void* (*gtk_widget_get_accessible)(void* widget);
  void (*gtk_widget_set_no_show_all)(void* widget, gboolean no_show_all);
  void (*gtk_widget_set_size_request)(void* widget, gint width, gint height);
  void (*gtk_widget_set_sensitive)(void* widget, gboolean sensitive);
  gboolean (*gtk_widget_get_sensitive)(void* widget);
  void (*gtk_widget_queue_draw)(void* widget);
  void (*gtk_widget_get_allocation)(void* widget, GtkAllocation* allocation);
  gboolean (*gtk_widget_translate_coordinates)(void* src_widget, void* dest_widget, gint src_x, gint src_y, gint* dest_x, gint* dest_y);
  void (*gtk_widget_draw)(void* widget, void* cr);
  void (*gtk_widget_destroy)(void* widget);

  void (*gtk_container_add)(void* container, void* widget);
  void (*gtk_container_check_resize)(void* container);
  GList* (*gtk_container_get_children)(void* container);
  void* (*gtk_container_get_focus_child)(void* container);
  void (*gtk_container_set_focus_chain)(void* container, GList* widgets);
  void* (*gtk_fixed_new)(void);
  void (*gtk_fixed_put)(void* fixed, void* widget, gint x, gint y);
  void (*gtk_fixed_move)(void* fixed, void* widget, gint x, gint y);

  void* (*gtk_scrolled_window_new)(void* hadjustment, void* vadjustment);
  void (*gtk_scrolled_window_set_policy)(void* scrolled_window, int hscrollbar_policy, int vscrollbar_policy);
  void (*gtk_scrolled_window_set_propagate_natural_width)(void* scrolled_window, gboolean propagate);
  void (*gtk_scrolled_window_set_propagate_natural_height)(void* scrolled_window, gboolean propagate);


  void* (*gtk_label_new)(const char* str);
  void (*gtk_label_set_text)(void* label, const char* str);
  const char* (*gtk_label_get_text)(void* label);
  void (*gtk_label_set_xalign)(void* label, float xalign);
  void (*gtk_label_set_yalign)(void* label, float yalign);
  void (*gtk_label_set_line_wrap)(void* label, gboolean wrap);
  void (*gtk_label_set_line_wrap_mode)(void* label, int wrap_mode);
  void (*gtk_label_set_justify)(void* label, int jtype);

  void* (*gtk_button_new_with_label)(const char* label);
  void* (*gtk_toggle_button_new_with_label)(const char* label);
  void (*gtk_button_set_label)(void* button, const char* label);
  const char* (*gtk_button_get_label)(void* button);

  void* (*gtk_check_button_new_with_label)(const char* label);
  void (*gtk_toggle_button_set_active)(void* toggle_button, gboolean is_active);
  gboolean (*gtk_toggle_button_get_active)(void* toggle_button);

  void* (*gtk_combo_box_text_new)(void);
  void (*gtk_combo_box_text_append_text)(void* combo_box, const char* text);
  void (*gtk_combo_box_text_remove_all)(void* combo_box);
  gint (*gtk_combo_box_get_active)(void* combo_box);
  void (*gtk_combo_box_set_active)(void* combo_box, gint index_);
  GList* (*gtk_cell_layout_get_cells)(void* cell_layout);

  void* (*gtk_entry_new)(void);
  void (*gtk_entry_set_text)(void* entry, const char* text);
  const char* (*gtk_entry_get_text)(void* entry);
  void (*gtk_entry_set_max_length)(void* entry, gint max);
  void (*gtk_entry_set_width_chars)(void* entry, gint n_chars);
  void (*gtk_editable_set_editable)(void* editable, gboolean is_editable);
  gboolean (*gtk_editable_get_editable)(void* editable);

  void* (*gtk_text_view_new)(void);
  void* (*gtk_text_view_get_buffer)(void* text_view);
  void (*gtk_text_view_set_editable)(void* text_view, gboolean setting);
  gboolean (*gtk_text_view_get_editable)(void* text_view);
  void (*gtk_text_view_set_cursor_visible)(void* text_view, gboolean setting);
  void (*gtk_text_view_set_wrap_mode)(void* text_view, int wrap_mode);
  void (*gtk_text_view_set_monospace)(void* text_view, gboolean monospace);
  void (*gtk_text_view_set_left_margin)(void* text_view, gint left_margin);
  void (*gtk_text_view_set_right_margin)(void* text_view, gint right_margin);
  void (*gtk_text_view_set_top_margin)(void* text_view, gint top_margin);
  void (*gtk_text_view_set_bottom_margin)(void* text_view, gint bottom_margin);
  void (*gtk_text_buffer_set_text)(void* buffer, const char* text, gint len);
  void (*gtk_text_buffer_get_bounds)(void* buffer, GtkTextIter* start, GtkTextIter* end);
  char* (*gtk_text_buffer_get_text)(void* buffer, const GtkTextIter* start, const GtkTextIter* end, gboolean include_hidden_chars);

  void* (*gtk_list_store_new)(gint n_columns, ...);
  void (*gtk_list_store_clear)(void* list_store);
  void (*gtk_list_store_append)(void* list_store, GtkTreeIter* iter);
  void (*gtk_list_store_set)(void* list_store, GtkTreeIter* iter, ...);
  void* (*gtk_tree_view_new_with_model)(void* model);
  void (*gtk_tree_view_set_headers_visible)(void* tree_view, gboolean headers_visible);
  void* (*gtk_cell_renderer_text_new)(void);
  void* (*gtk_tree_view_column_new_with_attributes)(const char* title, void* cell, ...);
  gint (*gtk_tree_view_append_column)(void* tree_view, void* column);
  void* (*gtk_tree_view_get_selection)(void* tree_view);
  void (*gtk_tree_view_set_cursor)(void* tree_view, void* path, void* column, gboolean start_editing);
  void (*gtk_tree_selection_set_mode)(void* selection, int type);
  void (*gtk_tree_selection_unselect_all)(void* selection);
  void (*gtk_tree_selection_select_path)(void* selection, void* path);
  gboolean (*gtk_tree_selection_get_selected)(void* selection, void** model, GtkTreeIter* iter);
  void* (*gtk_tree_model_get_path)(void* tree_model, GtkTreeIter* iter);
  gint* (*gtk_tree_path_get_indices)(void* path);
  void* (*gtk_tree_path_new_from_indices)(gint first_index, ...);
  void (*gtk_tree_path_free)(void* path);

  void* (*gtk_menu_new)(void);
  void* (*gtk_menu_item_new_with_label)(const char* label);
  void (*gtk_menu_item_set_label)(void* menu_item, const char* label);
  void* (*gtk_separator_menu_item_new)(void);
  void (*gtk_menu_shell_append)(void* menu_shell, void* child);

  void* (*gtk_message_dialog_new)(void* parent, int flags, int type, int buttons, const char* message_format, ...);
  void (*gtk_message_dialog_format_secondary_text)(void* message_dialog, const char* message_format, ...);
  void* (*gtk_dialog_add_button)(void* dialog, const char* button_text, gint response_id);
  void (*gtk_dialog_set_default_response)(void* dialog, gint response_id);
  void (*gtk_dialog_response)(void* dialog, gint response_id);
  gint (*gtk_dialog_run)(void* dialog);

  void* (*gtk_file_chooser_native_new)(const char* title, void* parent, int action, const char* accept_label, const char* cancel_label);
  gint (*gtk_native_dialog_run)(void* self);
  void (*gtk_native_dialog_hide)(void* self);
  void (*gtk_native_dialog_destroy)(void* self);
  void* (*gtk_file_filter_new)(void);
  void (*gtk_file_filter_set_name)(void* filter, const char* name);
  void (*gtk_file_filter_add_pattern)(void* filter, const char* pattern);
  void (*gtk_file_filter_add_mime_type)(void* filter, const char* mime_type);
  void (*gtk_file_chooser_add_filter)(void* chooser, void* filter);
  char* (*gtk_file_chooser_get_filename)(void* chooser);

  void* (*gtk_clipboard_get)(void* selection);
  void (*gtk_clipboard_set_text)(void* clipboard, const char* text, gint len);
  gboolean (*gtk_clipboard_set_with_data)(void* clipboard, const void* targets, guint n_targets,
                                          void (*get_func)(void*, void*, guint, void*),
                                          void (*clear_func)(void*, void*), void* user_data);
  void (*gtk_selection_data_set)(void* selection_data, void* type, gint format,
                                 const unsigned char* data, gint length);
  gboolean (*gtk_selection_data_set_text)(void* selection_data, const char* str, gint len);

  // Optional AppIndicator / Ayatana AppIndicator for StatusNotifierItem tray menu
  int has_indicator_api;
  void* (*app_indicator_new)(const char* id, const char* icon_name, int category);
  void (*app_indicator_set_status)(void* self, int status);
  void (*app_indicator_set_menu)(void* self, void* menu);
  void (*app_indicator_set_title)(void* self, const char* title);
  void (*app_indicator_set_icon_full)(void* self, const char* icon_name, const char* icon_desc);
} MdGtkSyms;

static MdGtkSyms gGtk;

static void* mdSym(void* handle, const char* name, int* missing) {
  void* p = dlsym(handle, name);
  if (p == NULL) {
    *missing = 1;
  }
  return p;
}

#define LOAD_SYM(lib, fn) (*(void**)(&gGtk.fn) = mdSym(gGtk.lib, #fn, &missing))

static void mdUnloadGtkSymbols(void) {
  if (gGtk.indicator_lib != NULL) {
    dlclose(gGtk.indicator_lib);
    gGtk.indicator_lib = NULL;
  }
  if (gGtk.gtk != NULL) {
    dlclose(gGtk.gtk);
    gGtk.gtk = NULL;
  }
  if (gGtk.gdk != NULL) {
    dlclose(gGtk.gdk);
    gGtk.gdk = NULL;
  }
  if (gGtk.cairo != NULL) {
    dlclose(gGtk.cairo);
    gGtk.cairo = NULL;
  }
  if (gGtk.gio != NULL) {
    dlclose(gGtk.gio);
    gGtk.gio = NULL;
  }
  if (gGtk.gobject != NULL) {
    dlclose(gGtk.gobject);
    gGtk.gobject = NULL;
  }
  if (gGtk.glib != NULL) {
    dlclose(gGtk.glib);
    gGtk.glib = NULL;
  }
  memset(&gGtk, 0, sizeof(gGtk));
}

static int mdLoadGtkSymbols(char* err_buf, size_t err_cap) {
  if (gGtk.loaded) {
    return 1;
  }
  gGtk.glib = dlopen("libglib-2.0.so.0", RTLD_LAZY | RTLD_LOCAL);
  gGtk.gobject = dlopen("libgobject-2.0.so.0", RTLD_LAZY | RTLD_LOCAL);
  gGtk.gio = dlopen("libgio-2.0.so.0", RTLD_LAZY | RTLD_LOCAL);
  gGtk.cairo = dlopen("libcairo.so.2", RTLD_LAZY | RTLD_LOCAL);
  gGtk.gdk = dlopen("libgdk-3.so.0", RTLD_LAZY | RTLD_LOCAL);
  gGtk.gtk = dlopen("libgtk-3.so.0", RTLD_LAZY | RTLD_LOCAL);

  if (!gGtk.glib || !gGtk.gobject || !gGtk.gio || !gGtk.cairo || !gGtk.gdk || !gGtk.gtk) {
    mdUnloadGtkSymbols();
    if (err_buf != NULL && err_cap > 0) {
      snprintf(err_buf, err_cap,
               "MicDrop desktop on Linux requires GTK 3 (libgtk-3.so.0); install libgtk-3-0 or use micdrop-host CLI subcommands");
    }
    return 0;
  }

  int missing = 0;
  LOAD_SYM(glib, g_free);
  LOAD_SYM(glib, g_error_free);
  LOAD_SYM(glib, g_list_free);
  LOAD_SYM(glib, g_set_prgname);
  LOAD_SYM(glib, g_set_application_name);
  LOAD_SYM(glib, g_timeout_add);
  LOAD_SYM(glib, g_idle_add);
  LOAD_SYM(glib, g_source_remove);
  LOAD_SYM(glib, g_filename_to_uri);
  LOAD_SYM(glib, g_variant_new);
  LOAD_SYM(glib, g_variant_unref);
  LOAD_SYM(glib, g_variant_get);
  LOAD_SYM(glib, g_variant_get_boolean);
  LOAD_SYM(glib, g_variant_is_of_type);
  LOAD_SYM(glib, g_variant_type_checked_);
  *(void**)(&gGtk.g_log_set_default_handler) = dlsym(gGtk.glib, "g_log_set_default_handler");
  *(void**)(&gGtk.g_log_default_handler) = dlsym(gGtk.glib, "g_log_default_handler");
  *(void**)(&gGtk.g_log_set_writer_func) = dlsym(gGtk.glib, "g_log_set_writer_func");
  *(void**)(&gGtk.g_log_writer_default) = dlsym(gGtk.glib, "g_log_writer_default");

  LOAD_SYM(gobject, g_signal_connect_data);
  LOAD_SYM(gobject, g_signal_handlers_disconnect_matched);
  LOAD_SYM(gobject, g_object_set);
  LOAD_SYM(gobject, g_object_get);
  LOAD_SYM(gobject, g_object_ref_sink);
  LOAD_SYM(gobject, g_object_set_data_full);
  LOAD_SYM(gobject, g_object_unref);
  LOAD_SYM(gobject, g_object_weak_ref);

  LOAD_SYM(gio, g_app_info_launch_default_for_uri);
  LOAD_SYM(gio, g_bus_get_sync);
  LOAD_SYM(gio, g_dbus_connection_new_for_address_sync);
  *(void**)(&gGtk.g_dbus_connection_close_sync) = dlsym(gGtk.gio, "g_dbus_connection_close_sync");
  LOAD_SYM(gio, g_dbus_connection_call);
  LOAD_SYM(gio, g_dbus_connection_call_sync);
  LOAD_SYM(gio, g_dbus_connection_signal_subscribe);
  LOAD_SYM(gio, g_dbus_connection_signal_unsubscribe);

  LOAD_SYM(cairo, cairo_image_surface_create);
  LOAD_SYM(cairo, cairo_image_surface_get_data);
  LOAD_SYM(cairo, cairo_image_surface_get_stride);
  LOAD_SYM(cairo, cairo_surface_flush);
  LOAD_SYM(cairo, cairo_surface_mark_dirty);
  LOAD_SYM(cairo, cairo_surface_destroy);
  LOAD_SYM(cairo, cairo_surface_write_to_png);
  LOAD_SYM(cairo, cairo_create);
  LOAD_SYM(cairo, cairo_destroy);
  LOAD_SYM(cairo, cairo_save);
  LOAD_SYM(cairo, cairo_restore);
  LOAD_SYM(cairo, cairo_translate);
  LOAD_SYM(cairo, cairo_scale);
  LOAD_SYM(cairo, cairo_set_source_rgb);
  LOAD_SYM(cairo, cairo_set_source_rgba);
  LOAD_SYM(cairo, cairo_set_source_surface);
  LOAD_SYM(cairo, cairo_get_source);
  LOAD_SYM(cairo, cairo_pattern_set_filter);
  LOAD_SYM(cairo, cairo_set_line_width);
  LOAD_SYM(cairo, cairo_set_line_cap);
  LOAD_SYM(cairo, cairo_set_line_join);
  LOAD_SYM(cairo, cairo_move_to);
  LOAD_SYM(cairo, cairo_line_to);
  LOAD_SYM(cairo, cairo_new_sub_path);
  LOAD_SYM(cairo, cairo_arc);
  LOAD_SYM(cairo, cairo_close_path);
  LOAD_SYM(cairo, cairo_rectangle);
  LOAD_SYM(cairo, cairo_fill);
  LOAD_SYM(cairo, cairo_fill_preserve);
  LOAD_SYM(cairo, cairo_stroke);
  LOAD_SYM(cairo, cairo_paint);

  LOAD_SYM(gdk, gdk_screen_get_default);
  LOAD_SYM(gdk, gdk_atom_intern_static_string);

  LOAD_SYM(gtk, gtk_init_check);
  LOAD_SYM(gtk, gtk_main);
  LOAD_SYM(gtk, gtk_main_quit);
  LOAD_SYM(gtk, gtk_events_pending);
  LOAD_SYM(gtk, gtk_main_iteration_do);
  LOAD_SYM(gtk, gtk_settings_get_default);
  LOAD_SYM(gtk, gtk_css_provider_new);
  LOAD_SYM(gtk, gtk_css_provider_load_from_data);
  LOAD_SYM(gtk, gtk_style_context_add_provider_for_screen);
  LOAD_SYM(gtk, gtk_widget_get_style_context);
  LOAD_SYM(gtk, gtk_style_context_add_class);
  LOAD_SYM(gtk, gtk_style_context_remove_class);
  LOAD_SYM(gtk, gtk_window_new);
  LOAD_SYM(gtk, gtk_window_set_title);
  LOAD_SYM(gtk, gtk_window_set_default_size);
  LOAD_SYM(gtk, gtk_window_set_position);
  LOAD_SYM(gtk, gtk_window_set_default_icon_name);
  LOAD_SYM(gtk, gtk_window_present);
  LOAD_SYM(gtk, gtk_window_iconify);
  LOAD_SYM(gtk, gtk_window_deiconify);
  LOAD_SYM(gtk, gtk_window_set_transient_for);
  LOAD_SYM(gtk, gtk_window_set_modal);
  LOAD_SYM(gtk, gtk_widget_show);
  LOAD_SYM(gtk, gtk_widget_show_all);
  LOAD_SYM(gtk, gtk_widget_hide);
  LOAD_SYM(gtk, gtk_widget_set_visible);
  LOAD_SYM(gtk, gtk_widget_get_visible);
  LOAD_SYM(gtk, gtk_widget_get_accessible);
  LOAD_SYM(gtk, gtk_widget_set_no_show_all);
  LOAD_SYM(gtk, gtk_widget_set_size_request);
  LOAD_SYM(gtk, gtk_widget_set_sensitive);
  LOAD_SYM(gtk, gtk_widget_get_sensitive);
  LOAD_SYM(gtk, gtk_widget_queue_draw);
  LOAD_SYM(gtk, gtk_widget_get_allocation);
  LOAD_SYM(gtk, gtk_widget_translate_coordinates);
  LOAD_SYM(gtk, gtk_widget_draw);
  LOAD_SYM(gtk, gtk_widget_destroy);
  LOAD_SYM(gtk, gtk_container_add);
  LOAD_SYM(gtk, gtk_container_check_resize);
  LOAD_SYM(gtk, gtk_container_get_children);
  LOAD_SYM(gtk, gtk_container_get_focus_child);
  LOAD_SYM(gtk, gtk_container_set_focus_chain);
  LOAD_SYM(gtk, gtk_fixed_new);
  LOAD_SYM(gtk, gtk_fixed_put);
  LOAD_SYM(gtk, gtk_fixed_move);
  LOAD_SYM(gtk, gtk_scrolled_window_new);
  LOAD_SYM(gtk, gtk_scrolled_window_set_policy);
  LOAD_SYM(gtk, gtk_scrolled_window_set_propagate_natural_width);
  LOAD_SYM(gtk, gtk_scrolled_window_set_propagate_natural_height);
  LOAD_SYM(gtk, gtk_label_new);
  LOAD_SYM(gtk, gtk_label_set_text);
  LOAD_SYM(gtk, gtk_label_get_text);
  LOAD_SYM(gtk, gtk_label_set_xalign);
  LOAD_SYM(gtk, gtk_label_set_yalign);
  LOAD_SYM(gtk, gtk_label_set_line_wrap);
  LOAD_SYM(gtk, gtk_label_set_line_wrap_mode);
  LOAD_SYM(gtk, gtk_label_set_justify);
  LOAD_SYM(gtk, gtk_button_new_with_label);
  LOAD_SYM(gtk, gtk_toggle_button_new_with_label);
  LOAD_SYM(gtk, gtk_button_set_label);
  LOAD_SYM(gtk, gtk_button_get_label);
  LOAD_SYM(gtk, gtk_check_button_new_with_label);
  LOAD_SYM(gtk, gtk_toggle_button_set_active);
  LOAD_SYM(gtk, gtk_toggle_button_get_active);
  LOAD_SYM(gtk, gtk_combo_box_text_new);
  LOAD_SYM(gtk, gtk_combo_box_text_append_text);
  LOAD_SYM(gtk, gtk_combo_box_text_remove_all);
  LOAD_SYM(gtk, gtk_combo_box_get_active);
  LOAD_SYM(gtk, gtk_combo_box_set_active);
  LOAD_SYM(gtk, gtk_cell_layout_get_cells);
  LOAD_SYM(gtk, gtk_entry_new);
  LOAD_SYM(gtk, gtk_entry_set_text);
  LOAD_SYM(gtk, gtk_entry_get_text);
  LOAD_SYM(gtk, gtk_entry_set_max_length);
  LOAD_SYM(gtk, gtk_entry_set_width_chars);
  LOAD_SYM(gtk, gtk_editable_set_editable);
  LOAD_SYM(gtk, gtk_editable_get_editable);
  LOAD_SYM(gtk, gtk_text_view_new);
  LOAD_SYM(gtk, gtk_text_view_get_buffer);
  LOAD_SYM(gtk, gtk_text_view_set_editable);
  LOAD_SYM(gtk, gtk_text_view_get_editable);
  LOAD_SYM(gtk, gtk_text_view_set_cursor_visible);
  LOAD_SYM(gtk, gtk_text_view_set_wrap_mode);
  LOAD_SYM(gtk, gtk_text_view_set_monospace);
  LOAD_SYM(gtk, gtk_text_view_set_left_margin);
  LOAD_SYM(gtk, gtk_text_view_set_right_margin);
  LOAD_SYM(gtk, gtk_text_view_set_top_margin);
  LOAD_SYM(gtk, gtk_text_view_set_bottom_margin);
  LOAD_SYM(gtk, gtk_text_buffer_set_text);
  LOAD_SYM(gtk, gtk_text_buffer_get_bounds);
  LOAD_SYM(gtk, gtk_text_buffer_get_text);
  LOAD_SYM(gtk, gtk_list_store_new);
  LOAD_SYM(gtk, gtk_list_store_clear);
  LOAD_SYM(gtk, gtk_list_store_append);
  LOAD_SYM(gtk, gtk_list_store_set);
  LOAD_SYM(gtk, gtk_tree_view_new_with_model);
  LOAD_SYM(gtk, gtk_tree_view_set_headers_visible);
  LOAD_SYM(gtk, gtk_cell_renderer_text_new);
  LOAD_SYM(gtk, gtk_tree_view_column_new_with_attributes);
  LOAD_SYM(gtk, gtk_tree_view_append_column);
  LOAD_SYM(gtk, gtk_tree_view_get_selection);
  LOAD_SYM(gtk, gtk_tree_view_set_cursor);
  LOAD_SYM(gtk, gtk_tree_selection_set_mode);
  LOAD_SYM(gtk, gtk_tree_selection_unselect_all);
  LOAD_SYM(gtk, gtk_tree_selection_select_path);
  LOAD_SYM(gtk, gtk_tree_selection_get_selected);
  LOAD_SYM(gtk, gtk_tree_model_get_path);
  LOAD_SYM(gtk, gtk_tree_path_get_indices);
  LOAD_SYM(gtk, gtk_tree_path_new_from_indices);
  LOAD_SYM(gtk, gtk_tree_path_free);
  LOAD_SYM(gtk, gtk_menu_new);
  LOAD_SYM(gtk, gtk_menu_item_new_with_label);
  LOAD_SYM(gtk, gtk_menu_item_set_label);
  LOAD_SYM(gtk, gtk_separator_menu_item_new);
  LOAD_SYM(gtk, gtk_menu_shell_append);
  LOAD_SYM(gtk, gtk_message_dialog_new);
  LOAD_SYM(gtk, gtk_message_dialog_format_secondary_text);
  LOAD_SYM(gtk, gtk_dialog_add_button);
  LOAD_SYM(gtk, gtk_dialog_set_default_response);
  LOAD_SYM(gtk, gtk_dialog_response);
  LOAD_SYM(gtk, gtk_dialog_run);
  LOAD_SYM(gtk, gtk_file_chooser_native_new);
  LOAD_SYM(gtk, gtk_native_dialog_run);
  LOAD_SYM(gtk, gtk_native_dialog_hide);
  LOAD_SYM(gtk, gtk_native_dialog_destroy);
  LOAD_SYM(gtk, gtk_file_filter_new);
  LOAD_SYM(gtk, gtk_file_filter_set_name);
  LOAD_SYM(gtk, gtk_file_filter_add_pattern);
  LOAD_SYM(gtk, gtk_file_filter_add_mime_type);
  LOAD_SYM(gtk, gtk_file_chooser_add_filter);
  LOAD_SYM(gtk, gtk_file_chooser_get_filename);
  LOAD_SYM(gtk, gtk_clipboard_get);
  LOAD_SYM(gtk, gtk_clipboard_set_text);
  *(void**)(&gGtk.gtk_clipboard_set_with_data) = dlsym(gGtk.gtk, "gtk_clipboard_set_with_data");
  *(void**)(&gGtk.gtk_selection_data_set) = dlsym(gGtk.gtk, "gtk_selection_data_set");
  *(void**)(&gGtk.gtk_selection_data_set_text) = dlsym(gGtk.gtk, "gtk_selection_data_set_text");

  if (missing) {
    mdUnloadGtkSymbols();
    if (err_buf != NULL && err_cap > 0) {
      snprintf(err_buf, err_cap, "installed GTK 3 library is missing required symbols");
    }
    return 0;
  }

  gGtk.indicator_lib = dlopen("libayatana-appindicator3.so.1", RTLD_LAZY | RTLD_LOCAL);
  if (gGtk.indicator_lib == NULL) {
    gGtk.indicator_lib = dlopen("libappindicator3.so.1", RTLD_LAZY | RTLD_LOCAL);
  }
  if (gGtk.indicator_lib != NULL) {
    int ind_missing = 0;
    *(void**)(&gGtk.app_indicator_new) = mdSym(gGtk.indicator_lib, "app_indicator_new", &ind_missing);
    *(void**)(&gGtk.app_indicator_set_status) = mdSym(gGtk.indicator_lib, "app_indicator_set_status", &ind_missing);
    *(void**)(&gGtk.app_indicator_set_menu) = mdSym(gGtk.indicator_lib, "app_indicator_set_menu", &ind_missing);
    *(void**)(&gGtk.app_indicator_set_icon_full) = mdSym(gGtk.indicator_lib, "app_indicator_set_icon_full", &ind_missing);
    *(void**)(&gGtk.app_indicator_set_title) = dlsym(gGtk.indicator_lib, "app_indicator_set_title");
    if (!ind_missing) {
      gGtk.has_indicator_api = 1;
    } else {
      dlclose(gGtk.indicator_lib);
      gGtk.indicator_lib = NULL;
      gGtk.app_indicator_new = NULL;
      gGtk.app_indicator_set_status = NULL;
      gGtk.app_indicator_set_menu = NULL;
      gGtk.app_indicator_set_icon_full = NULL;
      gGtk.app_indicator_set_title = NULL;
    }
  }

  gGtk.loaded = 1;
  return 1;
}

#undef LOAD_SYM

typedef struct MdControlEntry {
  int id;
  int kind;
  int page;
  int x, y, w, h;
  int readonly_flag;
  int suppress_events;
  int button_style_set;
  int button_style;
  void* outer;
  void* widget;
  void* extra;
  void* selection;
  void* store_qr;
  int store_qr_size;
  char** popup_items;
  int item_count;
  struct MdControlEntry* next;
} MdControlEntry;

typedef struct {
  int initialized;
  int gtk_inited;
  int css_installed;
  int high_contrast;
  int headless_test;
  int allow_modals_in_test;
  int loop_running;
  int quit_requested;
  pthread_t main_thread;
  uintptr_t generation;
  int start_id;
  int stop_id;
  int exit_id;
  int toggle_target_id;
  guint timer_id;
  void* window;
  void* root_scroll;
  void* fixed;
  void* editor;
  int editor_list_id;
  int editor_back_id;
  void* indicator;
  int indicator_is_real;
  int test_indicator_present;
  int tray_available;
  void* tray_menu;
  void* tray_header_item;
  void* tray_toggle_item;
  void* dbus_conn;
  int dbus_conn_private;
  guint sni_watcher_sub_id;
  guint sni_owner_sub_id;
  void* active_dialog;
  void* active_native_dialog;
  void* qr_surface;
  int qr_size;
  int banner_offset;
  MdControlEntry* controls;
} MdAppState;

static MdAppState gApp;

typedef struct {
  char* app_title;
  char* cancel;
  char* confirm;
  char* import_title;
  char* import_filter;
  char* import_btn;
  char* cancel_btn;
  char* tray_open;
  char* tray_start;
  char* tray_stop;
  char* tray_quit;
  char* tray_stopped_header;
} MdChromeStringsOwned;

static MdChromeStringsOwned gStrings;

static const char* mdChrome(const char* val, const char* fallback) {
  return (val != NULL && val[0] != '\0') ? val : fallback;
}

static void mdSetOptStr(char** dst, const char* src) {
  free(*dst);
  *dst = NULL;
  if (src != NULL && src[0] != '\0') {
    size_t len = strlen(src);
    char* copy = (char*)malloc(len + 1);
    if (copy != NULL) {
      memcpy(copy, src, len + 1);
      *dst = copy;
    }
  }
}

void md_ui_set_strings(const MdChromeStrings* s) {
  if (s == NULL) {
    return;
  }
  mdSetOptStr(&gStrings.app_title, s->app_title);
  mdSetOptStr(&gStrings.cancel, s->cancel);
  mdSetOptStr(&gStrings.confirm, s->confirm);
  mdSetOptStr(&gStrings.import_title, s->import_title);
  mdSetOptStr(&gStrings.import_filter, s->import_filter);
  mdSetOptStr(&gStrings.import_btn, s->import_btn);
  mdSetOptStr(&gStrings.cancel_btn, s->cancel_btn);
  mdSetOptStr(&gStrings.tray_open, s->tray_open);
  mdSetOptStr(&gStrings.tray_start, s->tray_start);
  mdSetOptStr(&gStrings.tray_stop, s->tray_stop);
  mdSetOptStr(&gStrings.tray_quit, s->tray_quit);
  mdSetOptStr(&gStrings.tray_stopped_header, s->tray_stopped_header);
}
static int gTestSimIndicator = 0;
static int gTestHostOverride = -1;
static char* gTestDBusAddr = NULL;
static int gTestAllowModals = 0;
static int gLiveTrayObjects = 0;
static int gTrayIndicatorFinalized = 0;
static int gTrayMenuFinalized = 0;
static int gTrayMenuDestroyedBeforeIndicator = 0;
static int gGtkCriticalCount = 0;

static void mdLogDefaultHandler(const char* log_domain, int log_level, const char* message, gpointer user_data) {
  if ((log_level & MD_G_LOG_LEVEL_CRITICAL) != 0) {
    __atomic_add_fetch(&gGtkCriticalCount, 1, __ATOMIC_SEQ_CST);
  }
  if (gGtk.g_log_default_handler != NULL) {
    gGtk.g_log_default_handler(log_domain, log_level, message, user_data);
  }
}

static int mdLogWriter(int log_level, const void* fields, size_t n_fields, gpointer user_data) {
  if ((log_level & MD_G_LOG_LEVEL_CRITICAL) != 0) {
    __atomic_add_fetch(&gGtkCriticalCount, 1, __ATOMIC_SEQ_CST);
  }
  if (gGtk.g_log_writer_default != NULL) {
    return gGtk.g_log_writer_default(log_level, fields, n_fields, user_data);
  }
  return 1;
}

static char* mdDupStr(const char* s) {
  if (s == NULL) {
    s = "";
  }
  size_t len = strlen(s);
  char* out = (char*)malloc(len + 1);
  if (out != NULL) {
    memcpy(out, s, len + 1);
  }
  return out;
}

static void mdFreePopupItems(MdControlEntry* e) {
  if (e == NULL || e->popup_items == NULL) {
    return;
  }
  for (int i = 0; i < e->item_count; i++) {
    free(e->popup_items[i]);
  }
  free(e->popup_items);
  e->popup_items = NULL;
  e->item_count = 0;
}

static MdControlEntry* mdFindEntry(int id) {
  for (MdControlEntry* cur = gApp.controls; cur != NULL; cur = cur->next) {
    if (cur->id == id) {
      return cur;
    }
  }
  return NULL;
}

static int mdDetectHighContrast(void) {
  void* settings = gGtk.gtk_settings_get_default();
  if (settings == NULL) {
    return 0;
  }
  char* theme_name = NULL;
  gGtk.g_object_get(settings, "gtk-theme-name", &theme_name, NULL);
  int hc = 0;
  if (theme_name != NULL) {
    if (strstr(theme_name, "HighContrast") != NULL || strstr(theme_name, "highcontrast") != NULL) {
      hc = 1;
    }
    gGtk.g_free(theme_name);
  }
  return hc;
}

static void mdInstallCss(int high_contrast) {
  if (gApp.css_installed) {
    return;
  }
  void* screen = gGtk.gdk_screen_get_default();
  if (screen == NULL) {
    return;
  }
  const char* layout_only_css =
      ".micdrop-slot, .micdrop-slot viewport { background-color: transparent; border: none; box-shadow: none; padding: 0; margin: 0; }\n"
      ".micdrop-section { font-size: 15px; font-weight: 600; }\n"
      ".micdrop-hint { font-size: 12px; }\n"
      ".micdrop-status { font-weight: 600; }\n"
      ".micdrop-root button { min-height: 0; min-width: 0; padding: 2px 10px; }\n"
      ".micdrop-root button.micdrop-btn-tab-active { font-weight: 700; border-width: 2px; }\n"
      ".micdrop-root entry { min-height: 0; min-width: 0; padding: 2px 8px; }\n"
      ".micdrop-root combobox button { min-height: 0; min-width: 0; padding: 2px 8px; }\n"
      ".micdrop-root checkbutton { min-height: 0; min-width: 0; padding: 0; }\n"
      ".micdrop-readonly { opacity: 0.72; }\n";

  const char* dark_css =
      ".micdrop-window, .micdrop-root { background-color: #202831; color: #E9EEF2; }\n"
      ".micdrop-slot, .micdrop-slot viewport { background-color: transparent; border: none; box-shadow: none; padding: 0; margin: 0; }\n"
      ".micdrop-title { color: #D4AC45; font-size: 22px; font-weight: 700; background-color: transparent; }\n"
      ".micdrop-section { color: #E9EEF2; font-size: 15px; font-weight: 600; background-color: transparent; }\n"
      ".micdrop-label { color: #E9EEF2; font-size: 13px; font-weight: 500; background-color: transparent; }\n"
      ".micdrop-hint { color: #BDC8D2; font-size: 12px; font-weight: 400; background-color: transparent; }\n"
      ".micdrop-status { color: #BDC8D2; font-size: 13px; font-weight: 600; background-color: transparent; }\n"
      ".micdrop-status.micdrop-tone-neutral { color: #BDC8D2; }\n"
      ".micdrop-status.micdrop-tone-ready { color: #D4AC45; }\n"
      ".micdrop-status.micdrop-tone-connected { color: #6AD49A; }\n"
      ".micdrop-status.micdrop-tone-attention { color: #F28B82; }\n"
      ".micdrop-root button {\n"
      "  min-height: 0; min-width: 0; padding: 2px 10px;\n"
      "  background-image: none; background-color: #344250;\n"
      "  color: #E9EEF2; border: 1px solid #465666; border-radius: 7px;\n"
      "  font-size: 13px; font-weight: 500; box-shadow: none; text-shadow: none;\n"
      "  transition: none;\n"
      "}\n"
      ".micdrop-root button:hover { background-color: #3E4F60; border-color: #5A6D80; }\n"
      ".micdrop-root button:active { background-color: #2B3642; }\n"
      ".micdrop-root button.micdrop-btn-primary {\n"
      "  background-color: #D4AC45; border-color: #D4AC45; color: #161C22; font-weight: 600;\n"
      "}\n"
      ".micdrop-root button.micdrop-btn-primary:hover { background-color: #E0BA57; border-color: #E0BA57; }\n"
      ".micdrop-root button.micdrop-btn-primary:active { background-color: #C29B37; border-color: #C29B37; }\n"
      ".micdrop-root button.micdrop-btn-destructive {\n"
      "  background-color: #3E272B; border-color: #7A4247; color: #F28B82; font-weight: 600;\n"
      "}\n"
      ".micdrop-root button.micdrop-btn-destructive:hover { background-color: #4E2F34; border-color: #9A5359; }\n"
      ".micdrop-root button.micdrop-btn-destructive:active { background-color: #331E22; }\n"
      ".micdrop-root button.micdrop-btn-tab {\n"
      "  background-color: #26303B; border-color: #394551; color: #BDC8D2; font-weight: 500;\n"
      "}\n"
      ".micdrop-root button.micdrop-btn-tab:hover { background-color: #2F3C4A; color: #E9EEF2; }\n"
      ".micdrop-root button.micdrop-btn-tab-active {\n"
      "  background-color: #353226; border-color: #D4AC45; color: #D4AC45; font-weight: 600;\n"
      "}\n"
      ".micdrop-root button.micdrop-btn-tab-active:hover { background-color: #3F3B2C; border-color: #D4AC45; color: #D4AC45; }\n"
      ".micdrop-root button:disabled,\n"
      ".micdrop-root button.micdrop-btn-primary:disabled,\n"
      ".micdrop-root button.micdrop-btn-destructive:disabled {\n"
      "  background-color: #25303B; color: #6E7E8E; border-color: #323F4D; font-weight: 400; opacity: 1.0;\n"
      "}\n"
      ".micdrop-root entry {\n"
      "  min-height: 0; min-width: 0; padding: 2px 8px;\n"
      "  background-image: none; background-color: #1B222A; color: #E9EEF2;\n"
      "  border: 1px solid #394551; border-radius: 6px; caret-color: #E9EEF2; font-size: 13px;\n"
      "  transition: none;\n"
      "}\n"
      ".micdrop-readonly { background-color: #25303B; color: #BDC8D2; opacity: 0.88; }\n"
      ".micdrop-root checkbutton { min-height: 0; min-width: 0; padding: 0; color: #E9EEF2; font-size: 13px; transition: none; }\n"
      ".micdrop-root checkbutton label { color: #E9EEF2; font-size: 13px; transition: none; }\n"
      ".micdrop-root checkbutton:disabled label { color: #6E7E8E; }\n"
      ".micdrop-root checkbutton check {\n"
      "  -gtk-icon-source: none; min-width: 14px; min-height: 14px;\n"
      "  background-image: none; background-color: #1B222A; border: 1px solid #465666; border-radius: 4px; color: #161C22;\n"
      "  transition: none;\n"
      "}\n"
      ".micdrop-root checkbutton check:checked {\n"
      "  -gtk-icon-source: none; background-color: #D4AC45; border-color: #D4AC45; color: #161C22;\n"
      "}\n"
      ".micdrop-root checkbutton:disabled check {\n"
      "  background-color: #25303B; border-color: #323F4D;\n"
      "}\n"
      ".micdrop-root checkbutton:disabled check:checked {\n"
      "  background-color: #323F4D; border-color: #465666;\n"
      "}\n"
      ".micdrop-root combobox button {\n"
      "  min-height: 0; min-width: 0; padding: 2px 8px;\n"
      "  background-image: none; background-color: #1B222A; color: #E9EEF2;\n"
      "  border: 1px solid #394551; border-radius: 6px; font-size: 13px; font-weight: 400;\n"
      "  transition: none;\n"
      "}\n"
      ".micdrop-root combobox:disabled button,\n"
      ".micdrop-root combobox button:disabled {\n"
      "  background-color: #25303B; color: #6E7E8E; border-color: #323F4D;\n"
      "}\n"
      ".micdrop-panel-scroll {\n"
      "  background-color: #1B222A; border: 1px solid #394551; border-radius: 6px;\n"
      "}\n"
      ".micdrop-panel-scroll textview, .micdrop-panel-scroll textview text {\n"
      "  background-color: #1B222A; color: #BDC8D2; font-size: 12px;\n"
      "}\n"
      ".micdrop-panel-scroll treeview {\n"
      "  background-color: #1B222A; color: #E9EEF2; font-size: 13px;\n"
      "}\n"
      ".micdrop-panel-scroll treeview:selected {\n"
      "  background-color: #35485C; color: #FFFFFF;\n"
      "}\n"
      ".micdrop-panel-scroll:disabled { opacity: 0.65; }\n";

  void* provider = gGtk.gtk_css_provider_new();
  if (provider == NULL) {
    return;
  }
  const char* css = high_contrast ? layout_only_css : dark_css;
  gGtk.gtk_css_provider_load_from_data(provider, css, -1, NULL);
  gGtk.gtk_style_context_add_provider_for_screen(screen, provider, MD_GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
  gGtk.g_object_unref(provider);
  gApp.css_installed = 1;
}

static void mdRoundedRect(void* cr, double x, double y, double w, double h, double r) {
  const double pi = 3.14159265358979323846;
  if (w <= 0.0 || h <= 0.0) {
    return;
  }
  if (r > w * 0.5) r = w * 0.5;
  if (r > h * 0.5) r = h * 0.5;
  gGtk.cairo_new_sub_path(cr);
  gGtk.cairo_arc(cr, x + w - r, y + r, r, -pi * 0.5, 0.0);
  gGtk.cairo_arc(cr, x + w - r, y + h - r, r, 0.0, pi * 0.5);
  gGtk.cairo_arc(cr, x + r, y + h - r, r, pi * 0.5, pi);
  gGtk.cairo_arc(cr, x + r, y + r, r, pi, pi * 1.5);
  gGtk.cairo_close_path(cr);
}

static int mdIsActiveMainThread(void) {
  return __atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) != 0 &&
         pthread_equal(pthread_self(), gApp.main_thread) != 0;
}

static gboolean mdOnRootDraw(void* widget, void* cr, gpointer user_data) {
  (void)user_data;
  if (!mdIsActiveMainThread() || gApp.high_contrast) {
    return 0;
  }
  GtkAllocation alloc;
  gGtk.gtk_widget_get_allocation(widget, &alloc);
  double width = (double)alloc.width;
  double height = (double)alloc.height;

  gGtk.cairo_set_source_rgb(cr, 0x20 / 255.0, 0x28 / 255.0, 0x31 / 255.0);
  gGtk.cairo_rectangle(cr, 0.0, 0.0, width, height);
  gGtk.cairo_fill(cr);

  double offset = gApp.banner_offset > 0 ? (double)gApp.banner_offset : 0.0;
  if (width > 60.0 && height > 290.0 + offset) {
    if (offset > 0.0) {
      mdRoundedRect(cr, 16.5, 10.5, width - 33.0, 35.0, 8.0);
      gGtk.cairo_set_source_rgb(cr, 0x35 / 255.0, 0x32 / 255.0, 0x26 / 255.0);
      gGtk.cairo_fill_preserve(cr);
      gGtk.cairo_set_source_rgb(cr, 0xD4 / 255.0, 0xAC / 255.0, 0x45 / 255.0);
      gGtk.cairo_set_line_width(cr, 1.0);
      gGtk.cairo_stroke(cr);
    }

    mdRoundedRect(cr, 16.5, 10.5 + offset, width - 33.0, 131.0, 10.0);
    gGtk.cairo_set_source_rgb(cr, 0x2A / 255.0, 0x35 / 255.0, 0x41 / 255.0);
    gGtk.cairo_fill_preserve(cr);
    gGtk.cairo_set_source_rgb(cr, 0x39 / 255.0, 0x45 / 255.0, 0x51 / 255.0);
    gGtk.cairo_set_line_width(cr, 1.0);
    gGtk.cairo_stroke(cr);

    mdRoundedRect(cr, 16.5, 192.5 + offset, width - 33.0, height - 279.0 - offset, 10.0);
    gGtk.cairo_set_source_rgb(cr, 0x2A / 255.0, 0x35 / 255.0, 0x41 / 255.0);
    gGtk.cairo_fill_preserve(cr);
    gGtk.cairo_set_source_rgb(cr, 0x39 / 255.0, 0x45 / 255.0, 0x51 / 255.0);
    gGtk.cairo_set_line_width(cr, 1.0);
    gGtk.cairo_stroke(cr);
  }
  return 0;
}

static gboolean mdOnQrDraw(void* widget, void* cr, gpointer user_data) {
  MdControlEntry* entry = (MdControlEntry*)user_data;
  if (!mdIsActiveMainThread() || entry == NULL) {
    return 0;
  }
  GtkAllocation alloc;
  gGtk.gtk_widget_get_allocation(widget, &alloc);
  double w = (double)alloc.width;
  double h = (double)alloc.height;
  if (w < 4.0 || h < 4.0) {
    return 0;
  }

  if (!gApp.high_contrast) {
    mdRoundedRect(cr, 0.5, 0.5, w - 1.0, h - 1.0, 8.0);
    gGtk.cairo_set_source_rgb(cr, 0x1B / 255.0, 0x22 / 255.0, 0x2A / 255.0);
    gGtk.cairo_fill_preserve(cr);
    gGtk.cairo_set_source_rgb(cr, 0x39 / 255.0, 0x45 / 255.0, 0x51 / 255.0);
    gGtk.cairo_set_line_width(cr, 1.0);
    gGtk.cairo_stroke(cr);
  }

  // Only the invitation control may display the live pairing surface.
  void* surface = entry->kind == MD_KIND_QR ? gApp.qr_surface : entry->store_qr;
  int size = entry->kind == MD_KIND_QR ? gApp.qr_size : entry->store_qr_size;
  if (surface != NULL && size > 0 && w > 20.0 && h > 20.0) {
    double dest_w = w - 16.0;
    double dest_h = h - 16.0;
    gGtk.cairo_save(cr);
    gGtk.cairo_translate(cr, 8.0, 8.0);
    gGtk.cairo_scale(cr, dest_w / (double)size, dest_h / (double)size);
    gGtk.cairo_set_source_surface(cr, surface, 0.0, 0.0);
    gGtk.cairo_pattern_set_filter(gGtk.cairo_get_source(cr), MD_CAIRO_FILTER_NEAREST);
    gGtk.cairo_paint(cr);
    gGtk.cairo_restore(cr);
  }
  return 0;
}

static void mdOnSizeAllocate(void* widget, GtkAllocation* allocation, gpointer user_data) {
  (void)widget;
  (void)allocation;
  (void)user_data;
  if (!mdIsActiveMainThread()) {
    return;
  }
  md_ui_layout();
}

static void mdRefreshTrayAvailability(void);

static gboolean mdOnWindowDelete(void* widget, void* event, gpointer user_data) {
  (void)event;
  (void)user_data;
  if (!mdIsActiveMainThread()) {
    return 1;
  }
  mdRefreshTrayAvailability();
  if (md_app_has_tray()) {
    gGtk.gtk_widget_hide(widget);
    return 1;
  }
  goMicDropEvent(gApp.exit_id, MD_EVENT_CLICK);
  return 1;
}

static gboolean mdOnTimer(gpointer user_data) {
  uintptr_t gen = (uintptr_t)user_data;
  if (!mdIsActiveMainThread() || gen != __atomic_load_n(&gApp.generation, __ATOMIC_ACQUIRE)) {
    return 0;
  }
  goMicDropTick();
  return __atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) ? 1 : 0;
}

static gboolean mdOnWake(gpointer user_data) {
  uintptr_t gen = (uintptr_t)user_data;
  if (mdIsActiveMainThread() && gen == __atomic_load_n(&gApp.generation, __ATOMIC_ACQUIRE)) {
    goMicDropTick();
  }
  return 0;
}

static gboolean mdOnWakeTest(gpointer user_data) {
  uintptr_t gen = (uintptr_t)user_data;
  if (mdIsActiveMainThread() && gen == __atomic_load_n(&gApp.generation, __ATOMIC_ACQUIRE)) {
    goMicDropDrainTestQueue();
  }
  return 0;
}

static void mdOnButtonClicked(void* widget, gpointer user_data) {
  (void)widget;
  if (!mdIsActiveMainThread()) {
    return;
  }
  MdControlEntry* entry = (MdControlEntry*)user_data;
  if (entry != NULL && !entry->suppress_events) {
    goMicDropEvent(entry->id, MD_EVENT_CLICK);
  }
}

static void mdOnCheckToggled(void* widget, gpointer user_data) {
  (void)widget;
  if (!mdIsActiveMainThread()) {
    return;
  }
  MdControlEntry* entry = (MdControlEntry*)user_data;
  if (entry != NULL && !entry->suppress_events) {
    goMicDropEvent(entry->id, MD_EVENT_CLICK);
  }
}

static gboolean mdOnCheckDrawAfter(void* widget, void* cr, gpointer user_data) {
  (void)user_data;
  if (!mdIsActiveMainThread() || gApp.high_contrast || !gGtk.gtk_toggle_button_get_active(widget)) {
    return 0;
  }
  GtkAllocation alloc;
  gGtk.gtk_widget_get_allocation(widget, &alloc);
  double cy = (double)alloc.height * 0.5;
  gGtk.cairo_save(cr);
  if (gGtk.gtk_widget_get_sensitive(widget)) {
    gGtk.cairo_set_source_rgb(cr, 0x16 / 255.0, 0x1C / 255.0, 0x22 / 255.0);
  } else {
    gGtk.cairo_set_source_rgb(cr, 0x8E / 255.0, 0x9B / 255.0, 0xA8 / 255.0);
  }
  gGtk.cairo_set_line_width(cr, 2.2);
  gGtk.cairo_set_line_cap(cr, 1);
  gGtk.cairo_set_line_join(cr, 1);
  gGtk.cairo_move_to(cr, 6.0, cy + 0.2);
  gGtk.cairo_line_to(cr, 9.0, cy + 3.2);
  gGtk.cairo_line_to(cr, 14.4, cy - 3.0);
  gGtk.cairo_stroke(cr);
  gGtk.cairo_restore(cr);
  return 0;
}

static void mdOnPopupChanged(void* widget, gpointer user_data) {
  (void)widget;
  if (!mdIsActiveMainThread()) {
    return;
  }
  MdControlEntry* entry = (MdControlEntry*)user_data;
  if (entry != NULL && !entry->suppress_events) {
    goMicDropEvent(entry->id, MD_EVENT_CHANGE);
  }
}

static void mdOnListSelectionChanged(void* selection, gpointer user_data) {
  (void)selection;
  if (!mdIsActiveMainThread()) {
    return;
  }
  MdControlEntry* entry = (MdControlEntry*)user_data;
  if (entry != NULL && !entry->suppress_events) {
    goMicDropEvent(entry->id, MD_EVENT_CHANGE);
  }
}

static void mdOnListRowActivated(void* tree_view, void* path, void* column, gpointer user_data) {
  (void)path;
  (void)column;
  if (!mdIsActiveMainThread()) {
    return;
  }
  MdControlEntry* entry = (MdControlEntry*)user_data;
  if (entry != NULL && !entry->suppress_events && gGtk.gtk_widget_get_sensitive(tree_view)) {
    goMicDropEvent(entry->id, MD_EVENT_DBLCLK);
  }
}

static void mdOnTrayOpen(void* menu_item, gpointer user_data) {
  (void)menu_item;
  (void)user_data;
  if (mdIsActiveMainThread()) {
    goMicDropShow();
  }
}

static void mdOnTrayToggle(void* menu_item, gpointer user_data) {
  (void)menu_item;
  (void)user_data;
  if (mdIsActiveMainThread()) {
    goMicDropEvent(gApp.toggle_target_id, MD_EVENT_CLICK);
  }
}

static void mdOnTrayQuit(void* menu_item, gpointer user_data) {
  (void)menu_item;
  (void)user_data;
  if (mdIsActiveMainThread()) {
    goMicDropEvent(gApp.exit_id, MD_EVENT_CLICK);
  }
}

static void mdAddClass(void* widget, const char* cls) {
  void* ctx = gGtk.gtk_widget_get_style_context(widget);
  if (ctx != NULL) {
    gGtk.gtk_style_context_add_class(ctx, cls);
  }
}

static void mdRemoveClass(void* widget, const char* cls) {
  void* ctx = gGtk.gtk_widget_get_style_context(widget);
  if (ctx != NULL) {
    gGtk.gtk_style_context_remove_class(ctx, cls);
  }
}

static void* mdEnsureDBus(void) {
  if (gApp.dbus_conn != NULL) {
    return gApp.dbus_conn;
  }
  GError* err = NULL;
  if (gTestDBusAddr != NULL && gTestDBusAddr[0] != '\0') {
    gApp.dbus_conn = gGtk.g_dbus_connection_new_for_address_sync(
        gTestDBusAddr, MD_G_DBUS_CONN_FLAGS_SESSION_CLIENT, NULL, NULL, &err);
    gApp.dbus_conn_private = gApp.dbus_conn != NULL ? 1 : 0;
  } else {
    gApp.dbus_conn = gGtk.g_bus_get_sync(MD_G_BUS_TYPE_SESSION, NULL, &err);
    gApp.dbus_conn_private = 0;
  }
  if (err != NULL) {
    gGtk.g_error_free(err);
  }
  return gApp.dbus_conn;
}

static int mdQueryStatusNotifierHost(void) {
  void* conn = mdEnsureDBus();
  if (conn == NULL) {
    return 0;
  }
  void* params = gGtk.g_variant_new("(ss)", "org.kde.StatusNotifierWatcher", "IsStatusNotifierHostRegistered");
  if (params == NULL) {
    return 0;
  }
  GError* err = NULL;
  void* reply = gGtk.g_dbus_connection_call_sync(
      conn,
      "org.kde.StatusNotifierWatcher",
      "/StatusNotifierWatcher",
      "org.freedesktop.DBus.Properties",
      "Get",
      params,
      gGtk.g_variant_type_checked_("(v)"),
      MD_G_DBUS_CALL_FLAGS_NO_AUTO_START,
      250,
      NULL,
      &err);
  if (err != NULL) {
    gGtk.g_error_free(err);
  }
  if (reply == NULL) {
    return 0;
  }
  void* inner = NULL;
  gGtk.g_variant_get(reply, "(v)", &inner);
  int registered = 0;
  if (inner != NULL) {
    if (gGtk.g_variant_is_of_type(inner, gGtk.g_variant_type_checked_("b"))) {
      registered = gGtk.g_variant_get_boolean(inner) ? 1 : 0;
    }
    gGtk.g_variant_unref(inner);
  }
  gGtk.g_variant_unref(reply);
  return registered;
}

static void mdApplyTrayAvailability(int available) {
  int prev = gApp.tray_available;
  int next = available != 0 ? 1 : 0;
  gApp.tray_available = next;
  if (prev != 0 && next == 0 && !gApp.headless_test && !gApp.quit_requested &&
      gApp.window != NULL && !gGtk.gtk_widget_get_visible(gApp.window)) {
    md_app_minimize_window();
  }
}

static void mdRefreshTrayAvailability(void) {
  if (gApp.indicator == NULL && !gApp.test_indicator_present) {
    mdApplyTrayAvailability(0);
    return;
  }
  if (gTestHostOverride >= 0) {
    mdApplyTrayAvailability(gTestHostOverride);
    return;
  }
  mdApplyTrayAvailability(mdQueryStatusNotifierHost());
}

static void mdOnSniSignal(void* connection, const char* sender_name,
                          const char* object_path, const char* interface_name,
                          const char* signal_name, void* parameters,
                          gpointer user_data) {
  (void)connection;
  (void)sender_name;
  (void)object_path;
  (void)interface_name;
  (void)signal_name;
  (void)parameters;
  (void)user_data;
  if (!mdIsActiveMainThread()) {
    return;
  }
  mdRefreshTrayAvailability();
}

static void mdOnIndicatorConnectionChanged(void* indicator, gboolean connected, gpointer user_data) {
  (void)indicator;
  (void)user_data;
  if (!mdIsActiveMainThread()) {
    return;
  }
  if (!connected && gTestHostOverride < 0) {
    mdApplyTrayAvailability(0);
    return;
  }
  mdRefreshTrayAvailability();
}

static void mdSubscribeSniSignals(void) {
  if (gApp.sni_watcher_sub_id != 0 || gApp.sni_owner_sub_id != 0) {
    return;
  }
  void* conn = mdEnsureDBus();
  if (conn == NULL) {
    return;
  }
  gApp.sni_watcher_sub_id = gGtk.g_dbus_connection_signal_subscribe(
      conn,
      "org.kde.StatusNotifierWatcher",
      NULL,
      NULL,
      "/StatusNotifierWatcher",
      NULL,
      0,
      mdOnSniSignal,
      NULL,
      NULL);
  gApp.sni_owner_sub_id = gGtk.g_dbus_connection_signal_subscribe(
      conn,
      "org.freedesktop.DBus",
      "org.freedesktop.DBus",
      "NameOwnerChanged",
      "/org/freedesktop/DBus",
      "org.kde.StatusNotifierWatcher",
      0,
      mdOnSniSignal,
      NULL,
      NULL);
}

static void mdOnTrayObjectFinalized(gpointer data, gpointer where_the_object_was) {
  (void)where_the_object_was;
  if ((intptr_t)data == 1) {
    __atomic_store_n(&gTrayMenuFinalized, 1, __ATOMIC_SEQ_CST);
  } else {
    __atomic_store_n(&gTrayIndicatorFinalized, 1, __ATOMIC_SEQ_CST);
  }
  __atomic_sub_fetch(&gLiveTrayObjects, 1, __ATOMIC_SEQ_CST);
}

static void mdTrackTrayObject(void* obj, int is_menu) {
  if (obj != NULL && gGtk.g_object_weak_ref != NULL) {
    __atomic_add_fetch(&gLiveTrayObjects, 1, __ATOMIC_SEQ_CST);
    gGtk.g_object_weak_ref(obj, mdOnTrayObjectFinalized, (gpointer)(intptr_t)is_menu);
  }
}

static void mdSetupTray(void) {
  gApp.tray_available = 0;
  gApp.indicator_is_real = 0;
  gApp.test_indicator_present = (!gApp.headless_test && gTestSimIndicator != 0) ? 1 : 0;
  __atomic_store_n(&gTrayIndicatorFinalized, 0, __ATOMIC_SEQ_CST);
  __atomic_store_n(&gTrayMenuFinalized, 0, __ATOMIC_SEQ_CST);
  __atomic_store_n(&gTrayMenuDestroyedBeforeIndicator, 0, __ATOMIC_SEQ_CST);
  __atomic_store_n(&gGtkCriticalCount, 0, __ATOMIC_SEQ_CST);
  if (gApp.headless_test) {
    return;
  }
  void* ind = NULL;
  int is_real = 0;
  if (gGtk.has_indicator_api) {
    ind = gGtk.app_indicator_new("micdrop-host", "audio-input-microphone-symbolic",
                                 MD_APP_INDICATOR_CATEGORY_APPLICATION_STATUS);
    is_real = ind != NULL ? 1 : 0;
  } else if (gApp.test_indicator_present) {
    // Allocate a plain GObject to mirror AppIndicator's sole sunk ownership of GtkMenu in tests.
    ind = gGtk.gtk_css_provider_new();
  }
  if (ind != NULL) {
    mdTrackTrayObject(ind, 0);
    if (is_real) {
      if (gGtk.app_indicator_set_title != NULL) {
        gGtk.app_indicator_set_title(ind, mdChrome(gStrings.app_title, "MicDrop"));
      }
      gGtk.app_indicator_set_status(ind, MD_APP_INDICATOR_STATUS_ACTIVE);
      gGtk.g_signal_connect_data(ind, "connection-changed", (GCallback)mdOnIndicatorConnectionChanged, NULL, NULL, 0);
    }

    void* menu = gGtk.gtk_menu_new();
    mdTrackTrayObject(menu, 1);

    void* header = gGtk.gtk_menu_item_new_with_label(mdChrome(gStrings.tray_stopped_header, "MicDrop · Stopped"));
    gGtk.gtk_widget_set_sensitive(header, 0);
    gGtk.gtk_menu_shell_append(menu, header);
    gGtk.gtk_menu_shell_append(menu, gGtk.gtk_separator_menu_item_new());

    void* open_item = gGtk.gtk_menu_item_new_with_label(mdChrome(gStrings.tray_open, "Open MicDrop"));
    gGtk.g_signal_connect_data(open_item, "activate", (GCallback)mdOnTrayOpen, NULL, NULL, 0);
    gGtk.gtk_menu_shell_append(menu, open_item);

    void* toggle_item = gGtk.gtk_menu_item_new_with_label(mdChrome(gStrings.tray_start, "Start host"));
    gGtk.g_signal_connect_data(toggle_item, "activate", (GCallback)mdOnTrayToggle, NULL, NULL, 0);
    gGtk.gtk_menu_shell_append(menu, toggle_item);

    gGtk.gtk_menu_shell_append(menu, gGtk.gtk_separator_menu_item_new());

    void* quit_item = gGtk.gtk_menu_item_new_with_label(mdChrome(gStrings.tray_quit, "Quit MicDrop"));
    gGtk.g_signal_connect_data(quit_item, "activate", (GCallback)mdOnTrayQuit, NULL, NULL, 0);
    gGtk.gtk_menu_shell_append(menu, quit_item);

    gGtk.gtk_widget_show_all(menu);
    if (is_real) {
      gGtk.app_indicator_set_menu(ind, menu);
    } else {
      gGtk.g_object_ref_sink(menu);
      gGtk.g_object_set_data_full(ind, "md-sim-menu", menu, gGtk.g_object_unref);
    }

    gApp.indicator = ind;
    gApp.indicator_is_real = is_real;
    gApp.tray_menu = menu;
    gApp.tray_header_item = header;
    gApp.tray_toggle_item = toggle_item;
    gApp.toggle_target_id = gApp.start_id;
  }
  if (gApp.indicator != NULL || gApp.test_indicator_present) {
    if (gTestHostOverride < 0 || gTestDBusAddr != NULL) {
      mdSubscribeSniSignals();
    }
    mdRefreshTrayAvailability();
  }
}

int md_app_init(const char* window_title, int headless_test, int start_id, int stop_id, int exit_id, char* err_buf, size_t err_cap) {
  const char* disp = getenv("DISPLAY");
  const char* wayland = getenv("WAYLAND_DISPLAY");
  if ((disp == NULL || disp[0] == '\0') && (wayland == NULL || wayland[0] == '\0')) {
    if (err_buf != NULL && err_cap > 0) {
      snprintf(err_buf, err_cap,
               "MicDrop desktop on Linux requires an active Wayland or X11 display; use micdrop-host CLI subcommands on headless systems");
    }
    return 0;
  }

  if (!mdLoadGtkSymbols(err_buf, err_cap)) {
    return 0;
  }

  if (!gApp.gtk_inited) {
    gGtk.g_set_prgname("micdrop");
    gGtk.g_set_application_name(mdChrome(gStrings.app_title, "MicDrop"));
    int argc = 0;
    char** argv = NULL;
    if (!gGtk.gtk_init_check(&argc, &argv)) {
      if (err_buf != NULL && err_cap > 0) {
        snprintf(err_buf, err_cap,
                 "GTK 3 could not connect to the display server; verify DISPLAY or WAYLAND_DISPLAY");
      }
      return 0;
    }
    if (gGtk.g_log_set_default_handler != NULL && gGtk.g_log_default_handler != NULL) {
      gGtk.g_log_set_default_handler(mdLogDefaultHandler, NULL);
    }
    if (gGtk.g_log_set_writer_func != NULL && gGtk.g_log_writer_default != NULL) {
      gGtk.g_log_set_writer_func(mdLogWriter, NULL, NULL);
    }
    gGtk.gtk_window_set_default_icon_name("audio-input-microphone");
    gApp.gtk_inited = 1;
  }

  gApp.main_thread = pthread_self();
  uintptr_t gen = __atomic_add_fetch(&gApp.generation, 1, __ATOMIC_SEQ_CST);
  gApp.quit_requested = 0;
  gApp.loop_running = 0;
  gApp.banner_offset = 0;
  gApp.active_dialog = NULL;
  gApp.active_native_dialog = NULL;

  gApp.high_contrast = mdDetectHighContrast();
  mdInstallCss(gApp.high_contrast);

  gApp.headless_test = headless_test != 0;
  gApp.allow_modals_in_test = gTestAllowModals != 0;
  gApp.start_id = start_id;
  gApp.stop_id = stop_id;
  gApp.exit_id = exit_id;
  gApp.toggle_target_id = start_id;

  void* window = gGtk.gtk_window_new(MD_GTK_WINDOW_TOPLEVEL);
  if (window == NULL) {
    if (err_buf != NULL && err_cap > 0) {
      snprintf(err_buf, err_cap, "cannot create GTK desktop window");
    }
    return 0;
  }
  gGtk.gtk_window_set_title(window, window_title != NULL ? window_title : "MicDrop");
  gGtk.gtk_window_set_default_size(window, 880, 720);
  if (!gApp.headless_test) {
    gGtk.gtk_window_set_position(window, MD_GTK_WIN_POS_CENTER);
  }
  mdAddClass(window, "micdrop-window");
  gGtk.g_signal_connect_data(window, "delete-event", (GCallback)mdOnWindowDelete, NULL, NULL, 0);

  void* root_scroll = gGtk.gtk_scrolled_window_new(NULL, NULL);
  gGtk.gtk_scrolled_window_set_policy(root_scroll, MD_GTK_POLICY_EXTERNAL, MD_GTK_POLICY_EXTERNAL);
  gGtk.gtk_widget_set_size_request(root_scroll, 860, 700);
  mdAddClass(root_scroll, "micdrop-slot");

  void* fixed = gGtk.gtk_fixed_new();
  mdAddClass(fixed, "micdrop-root");
  gGtk.g_signal_connect_data(fixed, "draw", (GCallback)mdOnRootDraw, NULL, NULL, 0);
  gGtk.g_signal_connect_data(fixed, "size-allocate", (GCallback)mdOnSizeAllocate, NULL, NULL, 0);

  gGtk.gtk_container_add(root_scroll, fixed);
  gGtk.gtk_container_add(window, root_scroll);
  gGtk.gtk_widget_show(fixed);
  gGtk.gtk_widget_show(root_scroll);

  gApp.window = window;
  gApp.root_scroll = root_scroll;
  gApp.fixed = fixed;
  gApp.editor = gGtk.gtk_fixed_new();
  gGtk.gtk_fixed_put(fixed, gApp.editor, 0, 0);
  gGtk.gtk_widget_show(gApp.editor);
  __atomic_store_n(&gApp.initialized, 1, __ATOMIC_RELEASE);

  mdSetupTray();
  gApp.timer_id = gGtk.g_timeout_add(250, mdOnTimer, (gpointer)gen);
  return 1;
}

int md_app_has_tray(void) {
  return ((gApp.indicator != NULL || gApp.test_indicator_present != 0) && gApp.tray_available != 0) ? 1 : 0;
}

static void mdFlushEvents(void) {
  if (!gGtk.loaded || !gApp.gtk_inited) {
    return;
  }
  int guard = 0;
  while (gGtk.gtk_events_pending() && guard < 256) {
    gGtk.gtk_main_iteration_do(0);
    guard++;
  }
}

static void mdCheckAllContainers(void) {
  if (!__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE)) {
    return;
  }
  if (gApp.window != NULL) {
    gGtk.gtk_container_check_resize(gApp.window);
  }
  if (gApp.root_scroll != NULL) {
    gGtk.gtk_container_check_resize(gApp.root_scroll);
  }
  if (gApp.fixed != NULL) {
    gGtk.gtk_container_check_resize(gApp.fixed);
  }
  for (MdControlEntry* e = gApp.controls; e != NULL; e = e->next) {
    if (e->outer != NULL && gGtk.gtk_widget_get_visible(e->outer)) {
      gGtk.gtk_container_check_resize(e->outer);
    }
  }
}

static void mdSyncLayout(void) {
  if (!gGtk.loaded || !gApp.gtk_inited || !__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE)) {
    return;
  }
  if (gApp.headless_test && gApp.window != NULL) {
    gGtk.gtk_widget_show(gApp.window);
  }
  md_ui_layout();
  mdCheckAllContainers();
  mdFlushEvents();
  md_ui_layout();
  mdCheckAllContainers();
  mdFlushEvents();
}

void md_app_show_window(int activate) {
  if (!__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) || gApp.window == NULL) {
    return;
  }
  gGtk.gtk_widget_show(gApp.window);
  if (gApp.headless_test) {
    mdSyncLayout();
    return;
  }
  gGtk.gtk_window_deiconify(gApp.window);
  if (activate) {
    gGtk.gtk_window_present(gApp.window);
  }
}

void md_app_hide_window(void) {
  if (!__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) || gApp.window == NULL) {
    return;
  }
  if (gApp.headless_test) {
    gGtk.gtk_widget_show(gApp.window);
    mdSyncLayout();
    return;
  }
  gGtk.gtk_widget_hide(gApp.window);
}

void md_app_minimize_window(void) {
  if (!__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) || gApp.window == NULL) {
    return;
  }
  if (gApp.headless_test) {
    gGtk.gtk_widget_show(gApp.window);
    mdSyncLayout();
    return;
  }
  gGtk.gtk_window_iconify(gApp.window);
  gGtk.gtk_widget_show(gApp.window);
}

void md_app_run(void) {
  if (!__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) || gApp.quit_requested) {
    return;
  }
  gApp.loop_running = 1;
  gGtk.gtk_main();
  gApp.loop_running = 0;
}

void md_app_stop_loop(void) {
  gApp.quit_requested = 1;
  if (gApp.loop_running) {
    gApp.loop_running = 0;
    gGtk.gtk_main_quit();
  }
}

void md_app_cleanup(void) {
  if (!__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE)) {
    return;
  }
  gApp.quit_requested = 1;
  md_ui_dismiss_modals();
  __atomic_store_n(&gApp.initialized, 0, __ATOMIC_RELEASE);
  gApp.tray_available = 0;
  gApp.test_indicator_present = 0;
  gApp.banner_offset = 0;
  gApp.active_dialog = NULL;
  gApp.active_native_dialog = NULL;
  if (gApp.timer_id != 0) {
    gGtk.g_source_remove(gApp.timer_id);
    gApp.timer_id = 0;
  }

  MdControlEntry* controls = gApp.controls;
  gApp.controls = NULL;
  for (MdControlEntry* cur = controls; cur != NULL; cur = cur->next) {
    cur->suppress_events = 1;
    if (cur->selection != NULL) {
      gGtk.g_signal_handlers_disconnect_matched(cur->selection, MD_G_SIGNAL_MATCH_DATA, 0, 0, NULL, NULL, cur);
    }
    if (cur->widget != NULL) {
      gGtk.g_signal_handlers_disconnect_matched(cur->widget, MD_G_SIGNAL_MATCH_DATA, 0, 0, NULL, NULL, cur);
    }
  }

  if (gApp.qr_surface != NULL) {
    gGtk.cairo_surface_destroy(gApp.qr_surface);
    gApp.qr_surface = NULL;
    gApp.qr_size = 0;
  }
  if (gApp.tray_menu != NULL) {
    int menu_alive = (__atomic_load_n(&gTrayMenuFinalized, __ATOMIC_SEQ_CST) == 0);
    int ind_alive = (__atomic_load_n(&gTrayIndicatorFinalized, __ATOMIC_SEQ_CST) == 0);
    gGtk.gtk_widget_destroy(gApp.tray_menu);
    if (menu_alive && ind_alive) {
      __atomic_store_n(&gTrayMenuDestroyedBeforeIndicator, 1, __ATOMIC_SEQ_CST);
    }
    gApp.tray_menu = NULL;
    gApp.tray_header_item = NULL;
    gApp.tray_toggle_item = NULL;
  }
  if (gApp.indicator != NULL) {
    if (gApp.indicator_is_real) {
      gGtk.g_signal_handlers_disconnect_matched(
          gApp.indicator, MD_G_SIGNAL_MATCH_FUNC, 0, 0, NULL, (gpointer)mdOnIndicatorConnectionChanged, NULL);
    }
    gGtk.g_object_unref(gApp.indicator);
    gApp.indicator = NULL;
    gApp.indicator_is_real = 0;
  }
  if (gApp.dbus_conn != NULL) {
    if (gApp.sni_watcher_sub_id != 0) {
      gGtk.g_dbus_connection_signal_unsubscribe(gApp.dbus_conn, gApp.sni_watcher_sub_id);
      gApp.sni_watcher_sub_id = 0;
    }
    if (gApp.sni_owner_sub_id != 0) {
      gGtk.g_dbus_connection_signal_unsubscribe(gApp.dbus_conn, gApp.sni_owner_sub_id);
      gApp.sni_owner_sub_id = 0;
    }
    if (gApp.dbus_conn_private && gGtk.g_dbus_connection_close_sync != NULL) {
      gGtk.g_dbus_connection_close_sync(gApp.dbus_conn, NULL, NULL);
    }
    gGtk.g_object_unref(gApp.dbus_conn);
    gApp.dbus_conn = NULL;
    gApp.dbus_conn_private = 0;
  }
  if (gApp.window != NULL) {
    gGtk.gtk_widget_destroy(gApp.window);
    gApp.window = NULL;
    gApp.root_scroll = NULL;
    gApp.fixed = NULL;
    gApp.editor = NULL;
  }

  while (controls != NULL) {
    MdControlEntry* next = controls->next;
    if (controls->store_qr != NULL) {
      gGtk.cairo_surface_destroy(controls->store_qr);
    }
    mdFreePopupItems(controls);
    free(controls);
    controls = next;
  }
  mdFlushEvents();
}

void md_app_dispatch_wake(void) {
  if (__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE)) {
    uintptr_t gen = __atomic_load_n(&gApp.generation, __ATOMIC_ACQUIRE);
    gGtk.g_idle_add(mdOnWake, (gpointer)gen);
  }
}

void md_app_wake_test(void) {
  if (__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE)) {
    uintptr_t gen = __atomic_load_n(&gApp.generation, __ATOMIC_ACQUIRE);
    gGtk.g_idle_add(mdOnWakeTest, (gpointer)gen);
  }
}

// Keep a layout slot in the Tab order only when there's content to scroll.
// Its interactive child keeps its own focus behavior.
static void mdOnSlotAllocated(void* slot, GtkAllocation* area, gpointer child) {
  GtkAllocation content;
  gGtk.gtk_widget_get_allocation(child, &content);
  gGtk.g_object_set(slot, "can-focus", content.width > area->width || content.height > area->height, NULL);
}

static void* mdWrapSlot(void* child, int w, int h) {
  void* sw = gGtk.gtk_scrolled_window_new(NULL, NULL);
  gGtk.g_signal_connect_data(sw, "size-allocate", (GCallback)mdOnSlotAllocated, child, NULL, 1);
  gGtk.gtk_scrolled_window_set_policy(sw, MD_GTK_POLICY_EXTERNAL, MD_GTK_POLICY_EXTERNAL);
  gGtk.gtk_widget_set_size_request(sw, w > 0 ? w : 100, h > 0 ? h : 28);
  mdAddClass(sw, "micdrop-slot");
  gGtk.gtk_container_add(sw, child);
  gGtk.gtk_widget_show_all(sw);
  gGtk.gtk_widget_set_no_show_all(sw, 1);
  return sw;
}

int md_ui_add_control(int id, int kind, const char* title, int page, int x, int y, int w, int h) {
  if (!gApp.initialized || gApp.fixed == NULL) {
    return 0;
  }
  MdControlEntry* entry = (MdControlEntry*)calloc(1, sizeof(MdControlEntry));
  if (entry == NULL) {
    return 0;
  }
  entry->id = id;
  entry->kind = kind;
  entry->page = page;
  entry->x = x;
  entry->y = y;
  entry->w = w;
  entry->h = h;

  const char* text = title != NULL ? title : "";
  int init_w = w > 0 ? w : 100;
  int init_h = h > 0 ? h : 28;

  switch (kind) {
    case MD_KIND_TITLE:
    case MD_KIND_SECTION:
    case MD_KIND_LABEL:
    case MD_KIND_HINT:
    case MD_KIND_STATUS: {
      void* lbl = gGtk.gtk_label_new(text);
      gGtk.gtk_label_set_xalign(lbl, 0.0f);
      gGtk.gtk_label_set_yalign(lbl, 0.0f);
      gGtk.gtk_label_set_line_wrap(lbl, 1);
      gGtk.gtk_label_set_line_wrap_mode(lbl, MD_PANGO_WRAP_WORD_CHAR);
      if (kind == MD_KIND_TITLE) {
        mdAddClass(lbl, "micdrop-title");
      } else if (kind == MD_KIND_SECTION) {
        mdAddClass(lbl, "micdrop-section");
      } else if (kind == MD_KIND_HINT) {
        mdAddClass(lbl, "micdrop-hint");
      } else if (kind == MD_KIND_STATUS) {
        mdAddClass(lbl, "micdrop-status");
      } else {
        mdAddClass(lbl, "micdrop-label");
      }
      entry->widget = lbl;
      entry->outer = mdWrapSlot(lbl, init_w, init_h);
      break;
    }
    case MD_KIND_BUTTON: {
      void* btn = gGtk.gtk_button_new_with_label(text);
      gGtk.g_signal_connect_data(btn, "clicked", (GCallback)mdOnButtonClicked, entry, NULL, 0);
      entry->widget = btn;
      entry->outer = mdWrapSlot(btn, init_w, init_h);
      break;
    }
    case MD_KIND_TAB: {
      // The look comes from the style classes, as for any button. The pressed state
      // is for assistive technology; md_ui_set_button_style keeps it with the style.
      void* tab = gGtk.gtk_toggle_button_new_with_label(text);
      gGtk.g_signal_connect_data(tab, "clicked", (GCallback)mdOnButtonClicked, entry, NULL, 0);
      entry->widget = tab;
      entry->outer = mdWrapSlot(tab, init_w, init_h);
      break;
    }
    case MD_KIND_CHECKBOX: {
      void* cb = gGtk.gtk_check_button_new_with_label(text);
      gGtk.g_signal_connect_data(cb, "toggled", (GCallback)mdOnCheckToggled, entry, NULL, 0);
      gGtk.g_signal_connect_data(cb, "draw", (GCallback)mdOnCheckDrawAfter, entry, NULL, 1);
      entry->widget = cb;
      entry->outer = mdWrapSlot(cb, init_w, init_h);
      break;
    }
    case MD_KIND_POPUP: {
      void* combo = gGtk.gtk_combo_box_text_new();
      GList* cells = gGtk.gtk_cell_layout_get_cells(combo);
      if (cells != NULL) {
        if (cells->data != NULL) {
          gGtk.g_object_set(cells->data, "ellipsize", MD_PANGO_ELLIPSIZE_END, NULL);
        }
        gGtk.g_list_free(cells);
      }
      gGtk.g_signal_connect_data(combo, "changed", (GCallback)mdOnPopupChanged, entry, NULL, 0);
      entry->widget = combo;
      entry->outer = mdWrapSlot(combo, init_w, init_h);
      break;
    }
    case MD_KIND_EDIT: {
      void* ed = gGtk.gtk_entry_new();
      gGtk.gtk_entry_set_width_chars(ed, 1);
      gGtk.gtk_entry_set_text(ed, text);
      entry->widget = ed;
      entry->outer = mdWrapSlot(ed, init_w, init_h);
      break;
    }
    case MD_KIND_MULTILINE: {
      void* sw = gGtk.gtk_scrolled_window_new(NULL, NULL);
      gGtk.gtk_scrolled_window_set_policy(sw, MD_GTK_POLICY_NEVER, MD_GTK_POLICY_AUTOMATIC);
      gGtk.gtk_scrolled_window_set_propagate_natural_width(sw, 0);
      gGtk.gtk_scrolled_window_set_propagate_natural_height(sw, 0);
      gGtk.gtk_widget_set_size_request(sw, init_w, init_h);
      mdAddClass(sw, "micdrop-panel-scroll");

      void* tv = gGtk.gtk_text_view_new();
      gGtk.gtk_text_view_set_editable(tv, 0);
      gGtk.gtk_text_view_set_cursor_visible(tv, 0);
      gGtk.gtk_text_view_set_wrap_mode(tv, MD_GTK_WRAP_WORD_CHAR);
      gGtk.gtk_text_view_set_monospace(tv, 0);
      gGtk.gtk_text_view_set_left_margin(tv, 10);
      gGtk.gtk_text_view_set_right_margin(tv, 10);
      gGtk.gtk_text_view_set_top_margin(tv, 8);
      gGtk.gtk_text_view_set_bottom_margin(tv, 8);
      void* buf = gGtk.gtk_text_view_get_buffer(tv);
      gGtk.gtk_text_buffer_set_text(buf, text, -1);

      gGtk.gtk_container_add(sw, tv);
      gGtk.gtk_widget_show_all(sw);
      gGtk.gtk_widget_set_no_show_all(sw, 1);
      entry->readonly_flag = 1;
      entry->widget = tv;
      entry->extra = buf;
      entry->outer = sw;
      break;
    }
    case MD_KIND_LIST: {
      void* sw = gGtk.gtk_scrolled_window_new(NULL, NULL);
      gGtk.gtk_scrolled_window_set_policy(sw, MD_GTK_POLICY_NEVER, MD_GTK_POLICY_AUTOMATIC);
      gGtk.gtk_scrolled_window_set_propagate_natural_width(sw, 0);
      gGtk.gtk_scrolled_window_set_propagate_natural_height(sw, 0);
      gGtk.gtk_widget_set_size_request(sw, init_w, init_h);
      mdAddClass(sw, "micdrop-panel-scroll");

      void* store = gGtk.gtk_list_store_new(1, (GType)MD_G_TYPE_STRING);
      void* tv = gGtk.gtk_tree_view_new_with_model(store);
      gGtk.g_object_unref(store);
      gGtk.gtk_tree_view_set_headers_visible(tv, 0);

      void* renderer = gGtk.gtk_cell_renderer_text_new();
      gGtk.g_object_set(renderer, "ellipsize", MD_PANGO_ELLIPSIZE_END, "xpad", 6, "ypad", 3, NULL);
      void* col = gGtk.gtk_tree_view_column_new_with_attributes("", renderer, "text", 0, NULL);
      gGtk.gtk_tree_view_append_column(tv, col);

      void* sel = gGtk.gtk_tree_view_get_selection(tv);
      gGtk.gtk_tree_selection_set_mode(sel, MD_GTK_SELECTION_SINGLE);
      gGtk.g_signal_connect_data(sel, "changed", (GCallback)mdOnListSelectionChanged, entry, NULL, 0);
      gGtk.g_signal_connect_data(tv, "row-activated", (GCallback)mdOnListRowActivated, entry, NULL, 0);

      gGtk.gtk_container_add(sw, tv);
      gGtk.gtk_widget_show_all(sw);
      gGtk.gtk_widget_set_no_show_all(sw, 1);
      entry->widget = tv;
      entry->extra = store;
      entry->selection = sel;
      entry->outer = sw;
      break;
    }
    case MD_KIND_STORE_QR: {
      void* card = gGtk.gtk_label_new("");
      gGtk.g_signal_connect_data(card, "draw", (GCallback)mdOnQrDraw, entry, NULL, 0);
      entry->widget = card;
      entry->outer = mdWrapSlot(card, init_w, init_h);
      break;
    }
    case MD_KIND_QR: {
      // Paint the card before the label draws its text. A separate
      // overlay can disappear in an offscreen GTK draw.
      void* card = gGtk.gtk_label_new(text);
      gGtk.gtk_label_set_line_wrap(card, 1);
      gGtk.gtk_label_set_line_wrap_mode(card, MD_PANGO_WRAP_WORD_CHAR);
      gGtk.gtk_label_set_justify(card, 2); // GTK_JUSTIFY_CENTER
      gGtk.gtk_label_set_xalign(card, 0.5f);
      gGtk.gtk_label_set_yalign(card, 0.5f);
      mdAddClass(card, "micdrop-hint");
      gGtk.g_signal_connect_data(card, "draw", (GCallback)mdOnQrDraw, entry, NULL, 0);
      entry->widget = card;
      entry->outer = mdWrapSlot(card, init_w, init_h);
      break;
    }
    default:
      free(entry);
      return 0;
  }

  if ((kind == MD_KIND_LIST || kind == MD_KIND_POPUP) && *text) {
    // Preserve the combo's native name, which follows the selected value.
    void* accessible = gGtk.gtk_widget_get_accessible(entry->widget);
    if (accessible != NULL) {
      gGtk.g_object_set(accessible, kind == MD_KIND_LIST ? "accessible-name" : "accessible-description", text, NULL);
    }
  }
  gGtk.gtk_fixed_put(page == MD_PHONE_EDITOR_PAGE ? gApp.editor : gApp.fixed, entry->outer, 0, 0);
  entry->next = gApp.controls;
  gApp.controls = entry;
  return 1;
}

void md_ui_finish_phone_editor(int list_id, int back_id) {
  // GtkFixed sorts by vertical centres, placing the tall list after Apply.
  // Use creation order just inside the editor. GTK still skips hidden fields.
  GList* chain = gGtk.gtk_container_get_children(gApp.editor);
  gGtk.gtk_container_set_focus_chain(gApp.editor, chain);
  gGtk.g_list_free(chain);
  gApp.editor_list_id = list_id;
  gApp.editor_back_id = back_id;
}

void md_ui_layout(void) {
  if (!gApp.initialized || gApp.fixed == NULL) {
    return;
  }
  GtkAllocation alloc;
  gGtk.gtk_widget_get_allocation(gApp.fixed, &alloc);
  int width = alloc.width >= 860 ? alloc.width : 880;
  int height = alloc.height >= 700 ? alloc.height : 720;
  int offset = gApp.banner_offset > 0 ? gApp.banner_offset : 0;

  for (MdControlEntry* e = gApp.controls; e != NULL; e = e->next) {
    int x = e->x;
    int y = e->y;
    int w = e->w;
    int h = e->h;
    if (x < 0) {
      x = width + x;
    }
    if (y < 0) {
      y = height + y;
    } else if (e->page != -2) {
      y += offset;
    }
    if (w < 0) {
      w = width - x + w;
    }
    if (w < 1) {
      w = 1;
    }
    if (h < 1) {
      h = 1;
    }
    gGtk.gtk_widget_set_size_request(e->outer, w, h);
    gGtk.gtk_fixed_move(e->page == MD_PHONE_EDITOR_PAGE ? gApp.editor : gApp.fixed, e->outer, x, y);
  }
  gGtk.gtk_widget_queue_draw(gApp.fixed);
}

void md_ui_select_page(int page) {
  if (!gApp.initialized) {
    return;
  }
  for (MdControlEntry* e = gApp.controls; e != NULL; e = e->next) {
    int show = 0;
    if (e->page == -2) {
      show = gApp.banner_offset > 0 ? 1 : 0;
    } else {
      show = (e->page < 0 || e->page == page) ? 1 : 0;
    }
    gGtk.gtk_widget_set_visible(e->outer, show);
  }
  if (gApp.fixed != NULL) {
    gGtk.gtk_widget_queue_draw(gApp.fixed);
  }
}

void md_ui_set_banner_offset(int offset) {
  if (!gApp.initialized) {
    return;
  }
  gApp.banner_offset = offset > 0 ? offset : 0;
  for (MdControlEntry* e = gApp.controls; e != NULL; e = e->next) {
    if (e->page == -2) {
      gGtk.gtk_widget_set_visible(e->outer, gApp.banner_offset > 0 ? 1 : 0);
    }
  }
  md_ui_layout();
}

// Losing focus as Apply disables would restart Tab at Stop host. Keep it
// on this setting, or on Back if the phone no longer reports settings.
static void mdMoveEditorFocus(MdControlEntry* e) {
  if (e->page != MD_PHONE_EDITOR_PAGE || gGtk.gtk_container_get_focus_child(gApp.editor) != e->outer) {
    return;
  }
  MdControlEntry* target = mdFindEntry(gApp.editor_list_id);
  if (!target || e == target || !gGtk.gtk_widget_get_visible(target->outer)) {
    target = mdFindEntry(gApp.editor_back_id);
  }
  if (target && target != e && gGtk.gtk_widget_get_visible(target->outer)) {
    gGtk.g_object_set(target->widget, "is-focus", 1, NULL);
  }
}

int md_ui_is_focus_for_test(int id) {
  MdControlEntry* e = mdFindEntry(id);
  gboolean focused = 0;
  if (e && gApp.headless_test) {
    gGtk.g_object_get(e->widget, "is-focus", &focused, NULL);
  }
  return focused;
}

void md_ui_set_visible(int id, int visible) {
  MdControlEntry* e = mdFindEntry(id);
  if (e != NULL) {
    if (!visible) {
      mdMoveEditorFocus(e);
    }
    gGtk.gtk_widget_set_visible(e->outer, visible != 0 ? 1 : 0);
  }
}

void md_ui_set_button_style(int id, int style) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || (e->kind != MD_KIND_BUTTON && e->kind != MD_KIND_TAB) || e->widget == NULL) {
    return;
  }
  if (e->kind != MD_KIND_TAB && e->button_style_set && e->button_style == style) {
    return;
  }
  e->button_style_set = 1;
  e->button_style = style;
  mdRemoveClass(e->widget, "micdrop-btn-primary");
  mdRemoveClass(e->widget, "micdrop-btn-destructive");
  mdRemoveClass(e->widget, "micdrop-btn-tab");
  mdRemoveClass(e->widget, "micdrop-btn-tab-active");
  switch (style) {
    case MD_STYLE_PRIMARY:
      mdAddClass(e->widget, "micdrop-btn-primary");
      break;
    case MD_STYLE_DESTRUCTIVE:
      mdAddClass(e->widget, "micdrop-btn-destructive");
      break;
    case MD_STYLE_TAB:
      mdAddClass(e->widget, "micdrop-btn-tab");
      break;
    case MD_STYLE_TAB_ACTIVE:
      mdAddClass(e->widget, "micdrop-btn-tab-active");
      break;
    default:
      break;
  }
  if (e->kind == MD_KIND_TAB) {
    // Setting the state emits "clicked", which must not reach Go as a click.
    e->suppress_events = 1;
    gGtk.gtk_toggle_button_set_active(e->widget, style == MD_STYLE_TAB_ACTIVE ? 1 : 0);
    e->suppress_events = 0;
  }
  gGtk.gtk_widget_queue_draw(e->widget);
}

void md_ui_set_status_tone(int id, int tone) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || e->widget == NULL) {
    return;
  }
  mdRemoveClass(e->widget, "micdrop-tone-neutral");
  mdRemoveClass(e->widget, "micdrop-tone-ready");
  mdRemoveClass(e->widget, "micdrop-tone-connected");
  mdRemoveClass(e->widget, "micdrop-tone-attention");
  switch (tone) {
    case MD_TONE_READY:
      mdAddClass(e->widget, "micdrop-tone-ready");
      break;
    case MD_TONE_CONNECTED:
      mdAddClass(e->widget, "micdrop-tone-connected");
      break;
    case MD_TONE_ATTENTION:
      mdAddClass(e->widget, "micdrop-tone-attention");
      break;
    default:
      mdAddClass(e->widget, "micdrop-tone-neutral");
      break;
  }
  gGtk.gtk_widget_queue_draw(e->widget);
}

void md_ui_set_text(int id, const char* text) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL) {
    return;
  }
  const char* s = text != NULL ? text : "";
  switch (e->kind) {
    case MD_KIND_TITLE:
    case MD_KIND_SECTION:
    case MD_KIND_LABEL:
    case MD_KIND_HINT:
    case MD_KIND_STATUS:
    case MD_KIND_QR:
      gGtk.gtk_label_set_text(e->widget, s);
      break;
    case MD_KIND_BUTTON:
    case MD_KIND_TAB:
    case MD_KIND_CHECKBOX:
      gGtk.gtk_button_set_label(e->widget, s);
      break;
    case MD_KIND_EDIT:
      gGtk.gtk_entry_set_text(e->widget, s);
      break;
    case MD_KIND_MULTILINE:
      if (e->extra != NULL) {
        gGtk.gtk_text_buffer_set_text(e->extra, s, -1);
      }
      break;
    default:
      break;
  }
}

char* md_ui_copy_text(int id) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL) {
    return mdDupStr("");
  }
  switch (e->kind) {
    case MD_KIND_TITLE:
    case MD_KIND_SECTION:
    case MD_KIND_LABEL:
    case MD_KIND_HINT:
    case MD_KIND_STATUS:
    case MD_KIND_QR:
      return mdDupStr(gGtk.gtk_label_get_text(e->widget));
    case MD_KIND_BUTTON:
    case MD_KIND_TAB:
    case MD_KIND_CHECKBOX:
      return mdDupStr(gGtk.gtk_button_get_label(e->widget));
    case MD_KIND_EDIT:
      return mdDupStr(gGtk.gtk_entry_get_text(e->widget));
    case MD_KIND_MULTILINE: {
      if (e->extra == NULL) {
        return mdDupStr("");
      }
      GtkTextIter start, end;
      gGtk.gtk_text_buffer_get_bounds(e->extra, &start, &end);
      char* raw = gGtk.gtk_text_buffer_get_text(e->extra, &start, &end, 0);
      char* copy = mdDupStr(raw);
      if (raw != NULL) {
        gGtk.g_free(raw);
      }
      return copy;
    }
    default:
      return mdDupStr("");
  }
}

// Avoid announcing the same field again when its editor is refreshed.
static void mdAccessibleText(void* accessible, const char* property, const char* text) {
  char* previous = NULL;
  gGtk.g_object_get(accessible, property, &previous, NULL);
  if (previous == NULL || strcmp(previous, text) != 0) {
    gGtk.g_object_set(accessible, property, text, NULL);
  }
  gGtk.g_free(previous);
}

void md_ui_set_field_accessibility(int id, int label_id, int effect_id) {
  MdControlEntry* e = mdFindEntry(id);
  MdControlEntry* label = mdFindEntry(label_id);
  MdControlEntry* effect = mdFindEntry(effect_id);
  if (e == NULL || label == NULL || effect == NULL) {
    return;
  }
  void* accessible = gGtk.gtk_widget_get_accessible(e->widget);
  if (accessible == NULL) {
    return;
  }
  const char* name = gGtk.gtk_label_get_text(label->widget);
  const char* detail = gGtk.gtk_label_get_text(effect->widget);
  if (e->kind == MD_KIND_POPUP) {
    // Preserve GTK's native accessible name, which tracks the selected item.
    char* description = NULL;
    if (asprintf(&description, "%s. %s", name, detail) >= 0) {
      mdAccessibleText(accessible, "accessible-description", description);
      free(description);
    }
  } else {
    mdAccessibleText(accessible, "accessible-name", name);
    mdAccessibleText(accessible, "accessible-description", detail);
  }
}

char* md_ui_copy_accessible_text_for_test(int id, int description) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || !gApp.headless_test) {
    return NULL;
  }
  char* text = NULL;
  gGtk.g_object_get(gGtk.gtk_widget_get_accessible(e->widget),
                    description ? "accessible-description" : "accessible-name", &text, NULL);
  char* copy = mdDupStr(text);
  gGtk.g_free(text);
  return copy;
}

void md_ui_set_enabled(int id, int enabled) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL) {
    return;
  }
  int flag = enabled != 0 ? 1 : 0;
  if (!flag) {
    mdMoveEditorFocus(e);
  }
  gGtk.gtk_widget_set_sensitive(e->widget, flag);
  if (e->kind == MD_KIND_LIST) {
    gGtk.gtk_widget_set_sensitive(e->outer, flag);
  }
  gGtk.gtk_widget_queue_draw(e->widget);
}

int md_ui_is_enabled(int id) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL) {
    return 0;
  }
  return gGtk.gtk_widget_get_sensitive(e->widget) ? 1 : 0;
}

void md_ui_set_readonly(int id, int readonly_flag) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL) {
    return;
  }
  int ro = readonly_flag != 0 ? 1 : 0;
  e->readonly_flag = ro;
  if (e->kind == MD_KIND_EDIT) {
    gGtk.gtk_editable_set_editable(e->widget, !ro);
    if (ro) {
      mdAddClass(e->widget, "micdrop-readonly");
    } else {
      mdRemoveClass(e->widget, "micdrop-readonly");
    }
  } else if (e->kind == MD_KIND_MULTILINE) {
    gGtk.gtk_text_view_set_editable(e->widget, !ro);
  }
}

int md_ui_is_readonly(int id) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL) {
    return 0;
  }
  if (e->kind == MD_KIND_EDIT) {
    return gGtk.gtk_editable_get_editable(e->widget) ? 0 : 1;
  }
  return e->readonly_flag ? 1 : 0;
}

void md_ui_set_checked(int id, int checked) {
  MdControlEntry* e = mdFindEntry(id);
  if (e != NULL && e->kind == MD_KIND_CHECKBOX) {
    e->suppress_events = 1;
    gGtk.gtk_toggle_button_set_active(e->widget, checked != 0 ? 1 : 0);
    e->suppress_events = 0;
  }
}

int md_ui_is_checked(int id) {
  MdControlEntry* e = mdFindEntry(id);
  if (e != NULL && (e->kind == MD_KIND_CHECKBOX || e->kind == MD_KIND_TAB)) {
    return gGtk.gtk_toggle_button_get_active(e->widget) ? 1 : 0;
  }
  return 0;
}

void md_ui_set_max_length(int id, int max_len) {
  MdControlEntry* e = mdFindEntry(id);
  if (e != NULL && e->kind == MD_KIND_EDIT && max_len > 0) {
    gGtk.gtk_entry_set_max_length(e->widget, max_len);
  }
}

void md_ui_set_popup_items(int id, char** items, int count, int selected) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || e->kind != MD_KIND_POPUP) {
    return;
  }
  e->suppress_events = 1;
  mdFreePopupItems(e);
  gGtk.gtk_combo_box_text_remove_all(e->widget);

  if (count > 0 && items != NULL) {
    e->popup_items = (char**)calloc((size_t)count, sizeof(char*));
    if (e->popup_items != NULL) {
      e->item_count = count;
    }
    for (int i = 0; i < count; i++) {
      const char* s = items[i] != NULL ? items[i] : "";
      if (e->popup_items != NULL) {
        e->popup_items[i] = mdDupStr(s);
      }
      gGtk.gtk_combo_box_text_append_text(e->widget, s);
    }
  }
  if (selected >= 0 && selected < count) {
    gGtk.gtk_combo_box_set_active(e->widget, selected);
  } else {
    gGtk.gtk_combo_box_set_active(e->widget, -1);
  }
  e->suppress_events = 0;
}

int md_ui_popup_selected(int id) {
  MdControlEntry* e = mdFindEntry(id);
  if (e != NULL && e->kind == MD_KIND_POPUP) {
    return gGtk.gtk_combo_box_get_active(e->widget);
  }
  return -1;
}

int md_ui_popup_count(int id) {
  MdControlEntry* e = mdFindEntry(id);
  if (e != NULL && e->kind == MD_KIND_POPUP) {
    return e->item_count;
  }
  return 0;
}

int md_ui_popup_find_exact(int id, const char* title) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || e->kind != MD_KIND_POPUP || e->popup_items == NULL) {
    return -1;
  }
  const char* target = title != NULL ? title : "";
  for (int i = 0; i < e->item_count; i++) {
    if (e->popup_items[i] != NULL && strcmp(e->popup_items[i], target) == 0) {
      return i;
    }
  }
  return -1;
}

void md_ui_set_list_items(int id, char** items, int count, int selected, int reveal) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || e->kind != MD_KIND_LIST || e->extra == NULL || e->selection == NULL) {
    return;
  }
  e->suppress_events = 1;
  gGtk.gtk_list_store_clear(e->extra);
  e->item_count = count > 0 ? count : 0;

  for (int i = 0; i < count; i++) {
    GtkTreeIter iter;
    gGtk.gtk_list_store_append(e->extra, &iter);
    gGtk.gtk_list_store_set(e->extra, &iter, 0, items[i] != NULL ? items[i] : "", -1);
  }
  if (selected >= 0 && selected < count) {
    void* path = gGtk.gtk_tree_path_new_from_indices(selected, -1);
    if (path != NULL) {
      if (reveal) {
        // Restore keyboard navigation as well as the selection. GTK scrolls
        // just enough to bring the cursor into view without taking focus.
        gGtk.gtk_tree_view_set_cursor(e->widget, path, NULL, 0);
      } else {
        gGtk.gtk_tree_selection_select_path(e->selection, path);
      }
      gGtk.gtk_tree_path_free(path);
    }
  } else {
    gGtk.gtk_tree_selection_unselect_all(e->selection);
  }
  e->suppress_events = 0;
}

int md_ui_list_selected(int id) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || e->kind != MD_KIND_LIST || e->selection == NULL) {
    return -1;
  }
  void* model = NULL;
  GtkTreeIter iter;
  if (!gGtk.gtk_tree_selection_get_selected(e->selection, &model, &iter) || model == NULL) {
    return -1;
  }
  void* path = gGtk.gtk_tree_model_get_path(model, &iter);
  if (path == NULL) {
    return -1;
  }
  gint* indices = gGtk.gtk_tree_path_get_indices(path);
  int idx = indices != NULL ? (int)indices[0] : -1;
  gGtk.gtk_tree_path_free(path);
  return idx;
}

void md_ui_list_select(int id, int selected) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || e->kind != MD_KIND_LIST || e->selection == NULL) {
    return;
  }
  e->suppress_events = 1;
  if (selected >= 0 && selected < e->item_count) {
    void* path = gGtk.gtk_tree_path_new_from_indices(selected, -1);
    if (path != NULL) {
      gGtk.gtk_tree_selection_select_path(e->selection, path);
      gGtk.gtk_tree_path_free(path);
    }
  } else {
    gGtk.gtk_tree_selection_unselect_all(e->selection);
  }
  e->suppress_events = 0;
}

static void* mdQrSurface(const uint8_t* rgba, int size_px) {
  if (rgba != NULL && size_px > 0) {
    void* surf = gGtk.cairo_image_surface_create(MD_CAIRO_FORMAT_ARGB32, size_px, size_px);
    if (surf != NULL) {
      gGtk.cairo_surface_flush(surf);
      unsigned char* dst = gGtk.cairo_image_surface_get_data(surf);
      int stride = gGtk.cairo_image_surface_get_stride(surf);
      if (dst != NULL && stride >= size_px * 4) {
        for (int y = 0; y < size_px; y++) {
          uint32_t* row = (uint32_t*)(dst + (size_t)y * (size_t)stride);
          const uint8_t* src = rgba + (size_t)y * (size_t)size_px * 4;
          for (int x = 0; x < size_px; x++) {
            uint32_t r = src[x * 4 + 0];
            uint32_t g = src[x * 4 + 1];
            uint32_t b = src[x * 4 + 2];
            uint32_t a = src[x * 4 + 3];
            uint32_t pr = (r * a + 127) / 255;
            uint32_t pg = (g * a + 127) / 255;
            uint32_t pb = (b * a + 127) / 255;
            row[x] = (a << 24) | (pr << 16) | (pg << 8) | pb;
          }
        }
        gGtk.cairo_surface_mark_dirty(surf);
        return surf;
      } else {
        gGtk.cairo_surface_destroy(surf);
      }
    }
  }
  return NULL;
}

void md_ui_set_store_qr(int id, const uint8_t* rgba, int size_px) {
  if (!gApp.initialized) {
    return;
  }
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || e->kind != MD_KIND_STORE_QR) {
    return;
  }
  if (e->store_qr != NULL) {
    gGtk.cairo_surface_destroy(e->store_qr);
  }
  e->store_qr = mdQrSurface(rgba, size_px);
  e->store_qr_size = e->store_qr != NULL ? size_px : 0;
  gGtk.gtk_widget_queue_draw(e->widget);
}

void md_ui_set_qr_rgba(const uint8_t* rgba, int size_px) {
  if (!gApp.initialized) {
    return;
  }
  if (gApp.qr_surface != NULL) {
    gGtk.cairo_surface_destroy(gApp.qr_surface);
  }
  gApp.qr_surface = mdQrSurface(rgba, size_px);
  gApp.qr_size = gApp.qr_surface != NULL ? size_px : 0;
  for (MdControlEntry* e = gApp.controls; e != NULL; e = e->next) {
    if (e->kind == MD_KIND_QR) {
      gGtk.gtk_widget_queue_draw(e->widget);
    }
  }
}

void md_ui_update_tray(const char* status, int running, int connected) {
  if (!gApp.initialized || gApp.indicator == NULL) {
    return;
  }
  char label[256];
  snprintf(label, sizeof(label), "%s", status != NULL ? status : "");
  const char* icon_name = "audio-input-microphone-symbolic";
  if (connected != 0) {
    icon_name = "audio-input-microphone";
  }
  if (gApp.indicator_is_real && gGtk.app_indicator_set_icon_full != NULL) {
    gGtk.app_indicator_set_icon_full(gApp.indicator, icon_name, label);
  }
  if (gApp.tray_header_item != NULL) {
    gGtk.gtk_menu_item_set_label(gApp.tray_header_item, label);
  }
  if (gApp.tray_toggle_item != NULL) {
    if (running != 0) {
      gGtk.gtk_menu_item_set_label(gApp.tray_toggle_item, mdChrome(gStrings.tray_stop, "Stop host"));
      gApp.toggle_target_id = gApp.stop_id;
    } else {
      gGtk.gtk_menu_item_set_label(gApp.tray_toggle_item, mdChrome(gStrings.tray_start, "Start host"));
      gApp.toggle_target_id = gApp.start_id;
    }
  }
}

void md_ui_notify(const char* title, const char* body, int warning) {
  (void)warning;
  if (!gApp.initialized || gApp.headless_test) {
    return;
  }
  void* conn = mdEnsureDBus();
  if (conn == NULL) {
    return;
  }
  void* params = gGtk.g_variant_new("(susssasa{sv}i)",
                                    "MicDrop",
                                    (guint32)0,
                                    "audio-input-microphone",
                                    title != NULL ? title : "MicDrop",
                                    body != NULL ? body : "",
                                    NULL,
                                    NULL,
                                    (gint32)-1);
  if (params == NULL) {
    return;
  }
  gGtk.g_dbus_connection_call(conn,
                              "org.freedesktop.Notifications",
                              "/org/freedesktop/Notifications",
                              "org.freedesktop.Notifications",
                              "Notify",
                              params,
                              NULL,
                              MD_G_DBUS_CALL_FLAGS_NONE,
                              2000,
                              NULL,
                              NULL,
                              NULL);
}

void md_ui_dismiss_modals(void) {
  if (!gGtk.loaded || !gApp.gtk_inited || !mdIsActiveMainThread()) {
    return;
  }
  if (gApp.active_dialog != NULL) {
    void* dlg = gApp.active_dialog;
    gApp.active_dialog = NULL;
    gGtk.gtk_dialog_response(dlg, MD_GTK_RESPONSE_CANCEL);
  }
  if (gApp.active_native_dialog != NULL) {
    void* chooser = gApp.active_native_dialog;
    gApp.active_native_dialog = NULL;
    gGtk.gtk_native_dialog_hide(chooser);
  }
}

int md_ui_has_active_modal(void) {
  return (gApp.active_dialog != NULL || gApp.active_native_dialog != NULL) ? 1 : 0;
}

static int gLiveModalObjects = 0;

static void mdOnModalObjectFinalized(gpointer data, gpointer where_the_object_was) {
  (void)data;
  (void)where_the_object_was;
  __atomic_sub_fetch(&gLiveModalObjects, 1, __ATOMIC_SEQ_CST);
}

static void mdTrackModalObject(void* obj) {
  if (obj != NULL && gGtk.g_object_weak_ref != NULL) {
    __atomic_add_fetch(&gLiveModalObjects, 1, __ATOMIC_SEQ_CST);
    gGtk.g_object_weak_ref(obj, mdOnModalObjectFinalized, NULL);
  }
}

static int mdCanRunModal(void) {
  return !(gApp.headless_test && !gApp.allow_modals_in_test) &&
         gGtk.loaded && gApp.gtk_inited &&
         __atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) != 0 &&
         !gApp.quit_requested;
}

void md_ui_show_error(const char* message) {
  if (gApp.headless_test && !gApp.allow_modals_in_test) {
    return;
  }
  if (!mdCanRunModal()) {
    if (__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) != 0 && gApp.quit_requested) {
      return;
    }
    const char* display = getenv("DISPLAY");
    const char* wayland = getenv("WAYLAND_DISPLAY");
    if ((display == NULL || display[0] == '\0') && (wayland == NULL || wayland[0] == '\0')) {
      return;
    }
    char err_buf[256];
    if (!gGtk.loaded && !mdLoadGtkSymbols(err_buf, sizeof(err_buf))) {
      return;
    }
    if (!gApp.gtk_inited) {
      int argc = 0;
      char** argv = NULL;
      if (!gGtk.gtk_init_check(&argc, &argv)) {
        return;
      }
      gApp.gtk_inited = 1;
    }
    const char* app_title = mdChrome(gStrings.app_title, "MicDrop");
    void* dlg = gGtk.gtk_message_dialog_new(NULL, 0, MD_GTK_MESSAGE_WARNING, MD_GTK_BUTTONS_OK, "%s", app_title);
    if (dlg == NULL) {
      return;
    }
    mdTrackModalObject(dlg);
    gGtk.gtk_message_dialog_format_secondary_text(dlg, "%s", message != NULL ? message : "");
    gGtk.gtk_dialog_run(dlg);
    gGtk.gtk_widget_destroy(dlg);
    int guard = 0;
    while (gGtk.gtk_events_pending != NULL && gGtk.gtk_events_pending() && guard < 256) {
      gGtk.gtk_main_iteration_do(0);
      guard++;
    }
    return;
  }
  void* dlg = gGtk.gtk_message_dialog_new(gApp.window, 1, MD_GTK_MESSAGE_WARNING, MD_GTK_BUTTONS_OK, "%s",
                                          mdChrome(gStrings.app_title, "MicDrop"));
  if (dlg == NULL) {
    return;
  }
  mdTrackModalObject(dlg);
  gGtk.gtk_message_dialog_format_secondary_text(dlg, "%s", message != NULL ? message : "");
  void* prev = gApp.active_dialog;
  gApp.active_dialog = dlg;
  gGtk.gtk_dialog_run(dlg);
  if (gApp.active_dialog == dlg) {
    gApp.active_dialog = prev;
  }
  gGtk.gtk_widget_destroy(dlg);
}

void md_ui_show_info(const char* title, const char* message) {
  if (!mdCanRunModal()) {
    return;
  }
  void* dlg = gGtk.gtk_message_dialog_new(gApp.window, 1, MD_GTK_MESSAGE_INFO, MD_GTK_BUTTONS_OK, "%s",
                                          title != NULL ? title : "MicDrop");
  if (dlg == NULL) {
    return;
  }
  mdTrackModalObject(dlg);
  gGtk.gtk_message_dialog_format_secondary_text(dlg, "%s", message != NULL ? message : "");
  void* prev = gApp.active_dialog;
  gApp.active_dialog = dlg;
  gGtk.gtk_dialog_run(dlg);
  if (gApp.active_dialog == dlg) {
    gApp.active_dialog = prev;
  }
  gGtk.gtk_widget_destroy(dlg);
}

int md_ui_confirm(const char* message) {
  if (!mdCanRunModal()) {
    return 0;
  }
  void* dlg = gGtk.gtk_message_dialog_new(gApp.window, 1, MD_GTK_MESSAGE_QUESTION, MD_GTK_BUTTONS_NONE, "%s",
                                          mdChrome(gStrings.app_title, "MicDrop"));
  if (dlg == NULL) {
    return 0;
  }
  mdTrackModalObject(dlg);
  gGtk.gtk_message_dialog_format_secondary_text(dlg, "%s", message != NULL ? message : "");
  gGtk.gtk_dialog_add_button(dlg, mdChrome(gStrings.cancel, "Cancel"), MD_GTK_RESPONSE_CANCEL);
  gGtk.gtk_dialog_add_button(dlg, mdChrome(gStrings.confirm, "Confirm"), MD_GTK_RESPONSE_ACCEPT);
  gGtk.gtk_dialog_set_default_response(dlg, MD_GTK_RESPONSE_CANCEL);
  void* prev = gApp.active_dialog;
  gApp.active_dialog = dlg;
  int resp = gGtk.gtk_dialog_run(dlg);
  if (gApp.active_dialog == dlg) {
    gApp.active_dialog = prev;
  }
  gGtk.gtk_widget_destroy(dlg);
  return (resp == MD_GTK_RESPONSE_ACCEPT && !gApp.quit_requested) ? 1 : 0;
}

char* md_ui_choose_json_file(void) {
  if (!mdCanRunModal()) {
    return NULL;
  }
  void* chooser = gGtk.gtk_file_chooser_native_new(
      mdChrome(gStrings.import_title, "Import private MicDrop remote configuration"),
      gApp.window,
      MD_GTK_FILE_CHOOSER_ACTION_OPEN,
      mdChrome(gStrings.import_btn, "_Import"),
      mdChrome(gStrings.cancel_btn, "_Cancel"));
  if (chooser == NULL) {
    return NULL;
  }
  mdTrackModalObject(chooser);
  void* filter = gGtk.gtk_file_filter_new();
  if (filter != NULL) {
    mdTrackModalObject(filter);
    gGtk.gtk_file_filter_set_name(filter, mdChrome(gStrings.import_filter, "JSON configuration (*.json)"));
    gGtk.gtk_file_filter_add_pattern(filter, "*.json");
    gGtk.gtk_file_filter_add_mime_type(filter, "application/json");
    gGtk.gtk_file_chooser_add_filter(chooser, filter);
  }
  void* prev = gApp.active_native_dialog;
  gApp.active_native_dialog = chooser;
  int resp = gGtk.gtk_native_dialog_run(chooser);
  if (gApp.active_native_dialog == chooser) {
    gApp.active_native_dialog = prev;
  }
  char* out = NULL;
  if (resp == MD_GTK_RESPONSE_ACCEPT && !gApp.quit_requested) {
    char* path = gGtk.gtk_file_chooser_get_filename(chooser);
    if (path != NULL) {
      out = mdDupStr(path);
      gGtk.g_free(path);
    }
  }
  gGtk.gtk_native_dialog_destroy(chooser);
  gGtk.g_object_unref(chooser);
  return out;
}

typedef struct {
  char* target;
  guint flags;
  guint info;
} MdGtkTargetEntry;

static void mdClipboardGet(void* clipboard, void* selection_data, guint info, void* user_data) {
  (void)clipboard;
  const char* secret = (const char*)user_data;
  if (secret == NULL) {
    return;
  }
  if (info == 1) {
    void* hint_atom = gGtk.gdk_atom_intern_static_string("x-kde-passwordManagerHint");
    gGtk.gtk_selection_data_set(selection_data, hint_atom, 8, (const unsigned char*)"secret", 6);
    return;
  }
  gGtk.gtk_selection_data_set_text(selection_data, secret, -1);
}

static void mdClipboardClear(void* clipboard, void* user_data) {
  (void)clipboard;
  free(user_data);
}

int md_ui_copy_clipboard(const char* text) {
  if (!gGtk.loaded || !gApp.gtk_inited || text == NULL) {
    return 0;
  }
  void* atom = gGtk.gdk_atom_intern_static_string("CLIPBOARD");
  void* cb = gGtk.gtk_clipboard_get(atom);
  if (cb == NULL) {
    return 0;
  }
  // Never call gtk_clipboard_store on pairing links (they contain enrollment secrets / remote tokens).
  if (gGtk.gtk_clipboard_set_with_data != NULL && gGtk.gtk_selection_data_set != NULL &&
      gGtk.gtk_selection_data_set_text != NULL) {
    char* copy = mdDupStr(text);
    if (copy == NULL) {
      return 0;
    }
    MdGtkTargetEntry targets[] = {
        {"UTF8_STRING", 0, 0},
        {"text/plain;charset=utf-8", 0, 0},
        {"STRING", 0, 0},
        {"TEXT", 0, 0},
        {"x-kde-passwordManagerHint", 0, 1},
    };
    if (gGtk.gtk_clipboard_set_with_data(cb, targets, 5, mdClipboardGet, mdClipboardClear, copy)) {
      return 1;
    }
    free(copy);
  }
  gGtk.gtk_clipboard_set_text(cb, text, -1);
  return 1;
}

int md_ui_open_path(const char* path) {
  if (!gGtk.loaded || path == NULL) {
    return 0;
  }
  GError* err = NULL;
  char* uri = gGtk.g_filename_to_uri(path, NULL, &err);
  if (err != NULL) {
    gGtk.g_error_free(err);
    err = NULL;
  }
  if (uri == NULL) {
    return 0;
  }
  gboolean ok = gGtk.g_app_info_launch_default_for_uri(uri, NULL, &err);
  if (err != NULL) {
    gGtk.g_error_free(err);
  }
  gGtk.g_free(uri);
  return ok ? 1 : 0;
}

int md_ui_open_url(const char* url) {
  if (!gGtk.loaded || url == NULL || strncmp(url, "https://", 8) != 0) {
    return 0;
  }
  GError* err = NULL;
  gboolean ok = gGtk.g_app_info_launch_default_for_uri(url, NULL, &err);
  if (err != NULL) {
    gGtk.g_error_free(err);
  }
  return ok ? 1 : 0;
}

int md_ui_control_visible_for_test(int id) {
  MdControlEntry* e = mdFindEntry(id);
  return e != NULL && e->outer != NULL && gGtk.gtk_widget_get_visible(e->outer);
}

int md_ui_selected_row_visible_for_test(int id) {
  // Newly inserted rows all report the same cell position until layout.
  mdSyncLayout();
  MdControlEntry* e = mdFindEntry(id);
  int row = md_ui_list_selected(id);
  if (row < 0 || !md_ui_control_visible_for_test(id)) {
    return 0;
  }
  void (*get_cell_area)(void*, void*, void*, GtkAllocation*);
  *(void**)(&get_cell_area) = dlsym(gGtk.gtk, "gtk_tree_view_get_cell_area");
  if (get_cell_area == NULL) {
    return 0;
  }
  void* path = gGtk.gtk_tree_path_new_from_indices(row, -1);
  if (path == NULL) {
    return 0;
  }
  GtkAllocation cell = {0}, view;
  get_cell_area(e->widget, path, NULL, &cell);
  gGtk.gtk_tree_path_free(path);
  gGtk.gtk_widget_get_allocation(e->widget, &view);
  return cell.height > 0 && cell.y >= 0 && cell.y + cell.height <= view.height;
}

int md_ui_check_bounds(int id, int* out_x, int* out_y, int* out_w, int* out_h, int* win_w, int* win_h) {
  MdControlEntry* e = mdFindEntry(id);
  if (e == NULL || !gApp.initialized || gApp.fixed == NULL) {
    return 0;
  }
  mdSyncLayout();
  GtkAllocation root_alloc, ctrl_alloc;
  gGtk.gtk_widget_get_allocation(gApp.fixed, &root_alloc);
  gGtk.gtk_widget_get_allocation(e->outer, &ctrl_alloc);

  int rel_x = ctrl_alloc.x - root_alloc.x;
  int rel_y = ctrl_alloc.y - root_alloc.y;
  gint tx = 0, ty = 0;
  if (gGtk.gtk_widget_translate_coordinates(e->outer, gApp.fixed, 0, 0, &tx, &ty)) {
    rel_x = tx;
    rel_y = ty;
  }

  if (out_x != NULL) *out_x = rel_x;
  if (out_y != NULL) *out_y = rel_y;
  if (out_w != NULL) *out_w = ctrl_alloc.width;
  if (out_h != NULL) *out_h = ctrl_alloc.height;
  if (win_w != NULL) *win_w = root_alloc.width;
  if (win_h != NULL) *win_h = root_alloc.height;
  return 1;
}

int md_ui_tab_from_for_test(int id) {
  MdControlEntry* start = mdFindEntry(id);
  if (start == NULL || !gApp.headless_test) {
    return 0;
  }
  gboolean (*child_focus)(void*, int);
  void* (*get_focus)(void*);
  gboolean (*is_ancestor)(void*, void*);
  *(void**)(&child_focus) = dlsym(gGtk.gtk, "gtk_widget_child_focus");
  *(void**)(&get_focus) = dlsym(gGtk.gtk, "gtk_window_get_focus");
  *(void**)(&is_ancestor) = dlsym(gGtk.gtk, "gtk_widget_is_ancestor");
  if (child_focus == NULL || get_focus == NULL || is_ancestor == NULL) {
    return 0;
  }
  mdSyncLayout();
  gGtk.g_object_set(start->widget, "is-focus", 1, NULL);
  if (get_focus(gApp.window) != start->widget || !child_focus(gApp.window, 0 /* GTK_DIR_TAB_FORWARD */)) {
    return 0;
  }
  void* focus = get_focus(gApp.window);
  for (MdControlEntry* e = gApp.controls; focus != NULL && e != NULL; e = e->next) {
    if (focus == e->widget || is_ancestor(focus, e->widget)) {
      return e->id; // Includes the button inside a picker.
    }
    if (focus == e->outer) {
      return -e->id; // The scroll pane itself.
    }
  }
  return 0;
}

int md_ui_capture_png(const char* out_path) {
  if (!gApp.initialized || gApp.window == NULL || gApp.fixed == NULL || out_path == NULL) {
    return 0;
  }
  mdSyncLayout();

  GtkAllocation alloc;
  gGtk.gtk_widget_get_allocation(gApp.fixed, &alloc);
  if (alloc.width < 1 || alloc.height < 1) {
    return 0;
  }
  void* surf = gGtk.cairo_image_surface_create(MD_CAIRO_FORMAT_ARGB32, alloc.width, alloc.height);
  if (surf == NULL) {
    return 0;
  }
  void* cr = gGtk.cairo_create(surf);
  if (cr == NULL) {
    gGtk.cairo_surface_destroy(surf);
    return 0;
  }
  gGtk.cairo_set_source_rgb(cr, 0x20 / 255.0, 0x28 / 255.0, 0x31 / 255.0);
  gGtk.cairo_paint(cr);
  gGtk.gtk_widget_draw(gApp.fixed, cr);
  gGtk.cairo_destroy(cr);

  int status = gGtk.cairo_surface_write_to_png(surf, out_path);
  gGtk.cairo_surface_destroy(surf);
  return status == 0 ? 1 : 0;
}

void md_ui_trigger(int id, int event_kind) {
  MdControlEntry* e = mdFindEntry(id);
  // A click flips a checkbox or a tab before its handler runs. Do the same here.
  if (e != NULL && (e->kind == MD_KIND_CHECKBOX || e->kind == MD_KIND_TAB) &&
      event_kind == MD_EVENT_CLICK) {
    if (!gGtk.gtk_widget_get_sensitive(e->widget)) {
      return;
    }
    e->suppress_events = 1;
    gboolean cur = gGtk.gtk_toggle_button_get_active(e->widget);
    gGtk.gtk_toggle_button_set_active(e->widget, !cur);
    e->suppress_events = 0;
  }
  goMicDropEvent(id, event_kind);
}

int md_ui_window_visible_for_test(void) {
  if (!__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) || gApp.window == NULL) {
    return 0;
  }
  return gGtk.gtk_widget_get_visible(gApp.window) ? 1 : 0;
}

void md_ui_close_window_for_test(void) {
  if (!__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE) || gApp.window == NULL) {
    return;
  }
  mdOnWindowDelete(gApp.window, NULL, NULL);
}

void md_test_configure_tray(int simulated_indicator, int host_override, const char* dbus_addr) {
  gTestSimIndicator = simulated_indicator != 0 ? 1 : 0;
  gTestHostOverride = host_override;
  free(gTestDBusAddr);
  gTestDBusAddr = (dbus_addr != NULL && dbus_addr[0] != '\0') ? mdDupStr(dbus_addr) : NULL;
  if (mdIsActiveMainThread()) {
    gApp.test_indicator_present = (!gApp.headless_test && gTestSimIndicator != 0) ? 1 : 0;
    mdRefreshTrayAvailability();
  }
}

void md_test_set_allow_modals(int allow) {
  gTestAllowModals = allow != 0 ? 1 : 0;
  if (__atomic_load_n(&gApp.initialized, __ATOMIC_ACQUIRE)) {
    gApp.allow_modals_in_test = gTestAllowModals;
  }
}

int md_test_live_modal_objects(void) {
  if (mdIsActiveMainThread()) {
    mdFlushEvents();
  }
  return __atomic_load_n(&gLiveModalObjects, __ATOMIC_SEQ_CST);
}

void md_test_tray_cleanup_stats(int* out_live_objects, int* out_destroyed_before_indicator, int* out_critical_logs) {
  if (gGtk.loaded && gApp.gtk_inited) {
    mdFlushEvents();
  }
  if (out_live_objects != NULL) {
    *out_live_objects = __atomic_load_n(&gLiveTrayObjects, __ATOMIC_SEQ_CST);
  }
  if (out_destroyed_before_indicator != NULL) {
    *out_destroyed_before_indicator = __atomic_load_n(&gTrayMenuDestroyedBeforeIndicator, __ATOMIC_SEQ_CST);
  }
  if (out_critical_logs != NULL) {
    *out_critical_logs = __atomic_load_n(&gGtkCriticalCount, __ATOMIC_SEQ_CST);
  }
}

#endif
