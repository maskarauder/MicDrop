// SPDX-License-Identifier: MPL-2.0
#if defined(__APPLE__) && defined(__aarch64__)

#import <Cocoa/Cocoa.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#import <UserNotifications/UserNotifications.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

#include "appkit_darwin.h"
#include "_cgo_export.h"

static BOOL mdHighContrast(void) {
  return [[NSWorkspace sharedWorkspace] accessibilityDisplayShouldIncreaseContrast];
}

static NSColor* mdColorRGB(uint8_t r, uint8_t g, uint8_t b) {
  return [NSColor colorWithSRGBRed:(CGFloat)r / 255.0
                             green:(CGFloat)g / 255.0
                              blue:(CGFloat)b / 255.0
                             alpha:1.0];
}

static NSColor* mdBackgroundColor(void) {
  if (mdHighContrast()) {
    return [NSColor windowBackgroundColor];
  }
  return mdColorRGB(0x20, 0x28, 0x31);
}

static NSColor* mdPanelColor(void) {
  if (mdHighContrast()) {
    return [NSColor controlBackgroundColor];
  }
  return mdColorRGB(0x2A, 0x35, 0x41);
}

static NSColor* mdInputColor(void) {
  if (mdHighContrast()) {
    return [NSColor textBackgroundColor];
  }
  return mdColorRGB(0x1B, 0x22, 0x2A);
}

static NSColor* mdBorderColor(void) {
  if (mdHighContrast()) {
    return [NSColor separatorColor];
  }
  return mdColorRGB(0x39, 0x45, 0x51);
}

static NSColor* mdForegroundColor(void) {
  if (mdHighContrast()) {
    return [NSColor labelColor];
  }
  return mdColorRGB(0xE9, 0xEE, 0xF2);
}

static NSColor* mdMutedColor(void) {
  if (mdHighContrast()) {
    return [NSColor secondaryLabelColor];
  }
  return mdColorRGB(0xBD, 0xC8, 0xD2);
}

static NSColor* mdGoldColor(void) {
  if (mdHighContrast()) {
    return [NSColor controlAccentColor];
  }
  return mdColorRGB(0xD4, 0xAC, 0x45);
}

static NSColor* mdConnectedColor(void) {
  if (mdHighContrast()) {
    return [NSColor controlAccentColor];
  }
  return mdColorRGB(0x6A, 0xD4, 0x9A);
}

static NSColor* mdAttentionColor(void) {
  if (mdHighContrast()) {
    return [NSColor systemRedColor];
  }
  return mdColorRGB(0xF2, 0x8B, 0x82);
}

static NSColor* mdListSelectColor(void) {
  if (mdHighContrast()) {
    return [NSColor selectedContentBackgroundColor];
  }
  return mdColorRGB(0x35, 0x48, 0x5C);
}

static NSString* mdString(const char* text) {
  if (text == NULL) {
    return @"";
  }
  NSString* s = [NSString stringWithUTF8String:text];
  return s != nil ? s : @"";
}

static char* mdDupUTF8(NSString* s) {
  if (s == nil) {
    s = @"";
  }
  const char* utf8 = [s UTF8String];
  if (utf8 == NULL) {
    utf8 = "";
  }
  size_t len = strlen(utf8);
  char* out = (char*)malloc(len + 1);
  if (out != NULL) {
    memcpy(out, utf8, len + 1);
  }
  return out;
}

@interface MicDropMaxLengthFormatter : NSFormatter
@property(nonatomic, assign) NSUInteger maxLength;
@end

@implementation MicDropMaxLengthFormatter
- (NSString*)stringForObjectValue:(id)obj {
  if ([obj isKindOfClass:[NSString class]]) {
    return (NSString*)obj;
  }
  return [obj description] ?: @"";
}

- (BOOL)getObjectValue:(out id _Nullable* _Nullable)obj
             forString:(NSString*)string
      errorDescription:(out NSString* _Nullable* _Nullable)error {
  (void)error;
  if (obj != NULL) {
    *obj = string ?: @"";
  }
  return YES;
}

- (BOOL)isPartialStringValid:(NSString* _Nonnull* _Nonnull)partialStringPtr
       proposedSelectedRange:(NSRangePointer)proposedSelRangePtr
              originalString:(NSString*)origString
       originalSelectedRange:(NSRange)origSelRange
            errorDescription:(NSString* _Nullable* _Nullable)error {
  (void)proposedSelRangePtr;
  (void)origString;
  (void)origSelRange;
  (void)error;
  if (self.maxLength > 0 && [*partialStringPtr length] > self.maxLength) {
    return NO;
  }
  return YES;
}
@end

@interface MicDropQRView : NSView
@property(nonatomic, strong, nullable) NSImage* qrImage;
@property(nonatomic, copy) NSString* placeholder;
- (void)setRGBAData:(nullable const uint8_t*)rgba size:(int)sizePx;
@end

@implementation MicDropQRView
- (BOOL)isFlipped {
  return YES;
}

- (void)setRGBAData:(nullable const uint8_t*)rgba size:(int)sizePx {
  if (rgba == NULL || sizePx <= 0) {
    self.qrImage = nil;
    [self setNeedsDisplay:YES];
    return;
  }
  NSBitmapImageRep* rep = [[NSBitmapImageRep alloc]
      initWithBitmapDataPlanes:NULL
                    pixelsWide:sizePx
                    pixelsHigh:sizePx
                 bitsPerSample:8
               samplesPerPixel:4
                      hasAlpha:YES
                      isPlanar:NO
                colorSpaceName:NSDeviceRGBColorSpace
                  bitmapFormat:0
                   bytesPerRow:sizePx * 4
                  bitsPerPixel:32];
  if (rep == nil || [rep bitmapData] == NULL) {
    self.qrImage = nil;
    [self setNeedsDisplay:YES];
    return;
  }
  memcpy([rep bitmapData], rgba, (size_t)sizePx * (size_t)sizePx * 4);
  NSImage* img = [[NSImage alloc] initWithSize:NSMakeSize(sizePx, sizePx)];
  [img addRepresentation:rep];
  self.qrImage = img;
  [self setNeedsDisplay:YES];
}

- (void)drawRect:(NSRect)dirtyRect {
  (void)dirtyRect;
  NSBezierPath* card = [NSBezierPath bezierPathWithRoundedRect:NSInsetRect(self.bounds, 0.5, 0.5)
                                                       xRadius:8.0
                                                       yRadius:8.0];
  [mdInputColor() setFill];
  [card fill];
  [mdBorderColor() setStroke];
  [card setLineWidth:1.0];
  [card stroke];

  if (self.qrImage != nil) {
    NSGraphicsContext* ctx = [NSGraphicsContext currentContext];
    [ctx saveGraphicsState];
    [ctx setImageInterpolation:NSImageInterpolationNone];
    NSRect dest = NSInsetRect(self.bounds, 8.0, 8.0);
    [self.qrImage drawInRect:dest
                    fromRect:NSZeroRect
                   operation:NSCompositingOperationSourceOver
                    fraction:1.0
              respectFlipped:YES
                       hints:nil];
    [ctx restoreGraphicsState];
    return;
  }

  NSMutableParagraphStyle* style = [[NSMutableParagraphStyle alloc] init];
  style.alignment = NSTextAlignmentCenter;
  style.lineBreakMode = NSLineBreakByWordWrapping;
  NSDictionary* attrs = @{
    NSFontAttributeName : [NSFont systemFontOfSize:12.0 weight:NSFontWeightRegular],
    NSForegroundColorAttributeName : mdMutedColor(),
    NSParagraphStyleAttributeName : style,
  };
  NSString* text = self.placeholder;
  NSRect textArea = NSInsetRect(self.bounds, 18.0, 0.0);
  NSRect measured = [text boundingRectWithSize:NSMakeSize(textArea.size.width, textArea.size.height)
                                       options:NSStringDrawingUsesLineFragmentOrigin
                                    attributes:attrs];
  NSRect drawBox = NSMakeRect(textArea.origin.x,
                              (self.bounds.size.height - measured.size.height) * 0.5,
                              textArea.size.width,
                              measured.size.height + 4.0);
  [text drawInRect:drawBox withAttributes:attrs];
}
@end

@interface MicDropButton : NSButton
@property(nonatomic, assign) int mdStyle;
@property(nonatomic, assign) BOOL mdIsTab;
@end

@implementation MicDropButton
- (void)setMdStyle:(int)mdStyle {
  BOOL changed = (_mdStyle != mdStyle);
  _mdStyle = mdStyle;
  BOOL stateChanged = NO;
  if (self.mdIsTab) {
    NSControlStateValue target = (mdStyle == MD_STYLE_TAB_ACTIVE) ? NSControlStateValueOn : NSControlStateValueOff;
    stateChanged = (self.state != target);
    if (stateChanged) {
      self.state = target;
      NSAccessibilityPostNotification(self, NSAccessibilityValueChangedNotification);
    }
  }
  if (changed || stateChanged) {
    [self setNeedsDisplay:YES];
  }
}

- (NSAccessibilityRole)accessibilityRole {
  if (self.mdIsTab) {
    return NSAccessibilityRadioButtonRole;
  }
  return [super accessibilityRole];
}

- (NSAccessibilitySubrole)accessibilitySubrole {
  if (self.mdIsTab) {
    return NSAccessibilityTabButtonSubrole;
  }
  return [super accessibilitySubrole];
}

- (id)accessibilityValue {
  if (self.mdIsTab) {
    return @(self.state == NSControlStateValueOn ? 1 : 0);
  }
  return [super accessibilityValue];
}

- (BOOL)isAccessibilitySelected {
  if (self.mdIsTab) {
    return self.state == NSControlStateValueOn;
  }
  return [super isAccessibilitySelected];
}

- (void)setEnabled:(BOOL)enabled {
  [super setEnabled:enabled];
  [self setNeedsDisplay:YES];
}

- (void)setHighlighted:(BOOL)highlighted {
  [super setHighlighted:highlighted];
  [self setNeedsDisplay:YES];
}

- (void)drawRect:(NSRect)dirtyRect {
  if (mdHighContrast()) {
    [super drawRect:dirtyRect];
    if (self.mdStyle == MD_STYLE_TAB_ACTIVE) {
      [[NSColor controlAccentColor] setFill];
      NSRectFill(NSMakeRect(6.0, self.bounds.size.height - 3.0, MAX(0.0, self.bounds.size.width - 12.0), 2.0));
    }
    return;
  }

  NSColor* fill = mdColorRGB(0x34, 0x42, 0x50);
  NSColor* border = mdColorRGB(0x46, 0x56, 0x66);
  NSColor* textColor = mdForegroundColor();
  NSFontWeight weight = NSFontWeightMedium;

  if (!self.isEnabled) {
    fill = mdColorRGB(0x25, 0x30, 0x3B);
    border = mdColorRGB(0x32, 0x3F, 0x4D);
    textColor = mdColorRGB(0x6E, 0x7E, 0x8E);
    weight = NSFontWeightRegular;
  } else {
    switch (self.mdStyle) {
      case MD_STYLE_PRIMARY:
        fill = self.isHighlighted ? mdColorRGB(0xC2, 0x9B, 0x37) : mdGoldColor();
        border = fill;
        textColor = mdColorRGB(0x16, 0x1C, 0x22);
        weight = NSFontWeightSemibold;
        break;
      case MD_STYLE_DESTRUCTIVE:
        fill = self.isHighlighted ? mdColorRGB(0x33, 0x1E, 0x22) : mdColorRGB(0x3E, 0x27, 0x2B);
        border = mdColorRGB(0x7A, 0x42, 0x47);
        textColor = mdAttentionColor();
        weight = NSFontWeightSemibold;
        break;
      case MD_STYLE_TAB:
        fill = self.isHighlighted ? mdColorRGB(0x2F, 0x3C, 0x4A) : mdColorRGB(0x26, 0x30, 0x3B);
        border = mdBorderColor();
        textColor = self.isHighlighted ? mdForegroundColor() : mdMutedColor();
        weight = NSFontWeightMedium;
        break;
      case MD_STYLE_TAB_ACTIVE:
        fill = mdColorRGB(0x35, 0x32, 0x26);
        border = mdGoldColor();
        textColor = mdGoldColor();
        weight = NSFontWeightSemibold;
        break;
      default:
        if (self.isHighlighted) {
          fill = mdColorRGB(0x2B, 0x36, 0x42);
        }
        break;
    }
  }

  NSRect rect = NSInsetRect(self.bounds, 0.5, 0.5);
  NSBezierPath* path = [NSBezierPath bezierPathWithRoundedRect:rect xRadius:7.0 yRadius:7.0];
  [fill setFill];
  [path fill];
  [border setStroke];
  [path setLineWidth:1.0];
  [path stroke];

  NSMutableParagraphStyle* style = [[NSMutableParagraphStyle alloc] init];
  style.alignment = NSTextAlignmentCenter;
  style.lineBreakMode = NSLineBreakByTruncatingTail;
  NSDictionary* attrs = @{
    NSFontAttributeName : [NSFont systemFontOfSize:13.0 weight:weight],
    NSForegroundColorAttributeName : textColor,
    NSParagraphStyleAttributeName : style,
  };
  NSString* title = self.title ?: @"";
  NSSize textSize = [title sizeWithAttributes:attrs];
  NSRect drawRect = NSMakeRect(8.0,
                               (self.bounds.size.height - textSize.height) * 0.5 - 0.5,
                               MAX(0.0, self.bounds.size.width - 16.0),
                               textSize.height + 2.0);
  [title drawInRect:drawRect withAttributes:attrs];
}
@end

@interface MicDropRowView : NSTableRowView
@end

@implementation MicDropRowView
- (void)drawSelectionInRect:(NSRect)dirtyRect {
  if (mdHighContrast()) {
    [super drawSelectionInRect:dirtyRect];
    return;
  }
  if (self.selectionHighlightStyle != NSTableViewSelectionHighlightStyleNone) {
    [mdListSelectColor() setFill];
    NSRectFill(self.bounds);
  }
}
@end

@interface MicDropFlippedView : NSView
@property(nonatomic, assign) int bannerOffset;
@end

@implementation MicDropFlippedView
- (BOOL)isFlipped {
  return YES;
}

- (void)resizeSubviewsWithOldSize:(NSSize)oldSize {
  [super resizeSubviewsWithOldSize:oldSize];
  md_ui_layout();
}

- (void)drawRect:(NSRect)dirtyRect {
  (void)dirtyRect;
  [mdBackgroundColor() setFill];
  NSRectFill(self.bounds);

  CGFloat width = self.bounds.size.width;
  CGFloat height = self.bounds.size.height;
  CGFloat offset = self.bannerOffset > 0 ? (CGFloat)self.bannerOffset : 0.0;
  if (!mdHighContrast() && width > 60.0 && height > 260.0 + offset) {
    if (offset > 0.0) {
      NSRect bannerRect = NSMakeRect(16.0, 10.0, width - 32.0, 36.0);
      NSBezierPath* bannerCard = [NSBezierPath bezierPathWithRoundedRect:bannerRect xRadius:8.0 yRadius:8.0];
      [mdColorRGB(0x35, 0x32, 0x26) setFill];
      [bannerCard fill];
      [mdGoldColor() setStroke];
      [bannerCard setLineWidth:1.0];
      [bannerCard stroke];
    }

    NSRect headerRect = NSMakeRect(16.0, 10.0 + offset, width - 32.0, 132.0);
    NSBezierPath* headerCard = [NSBezierPath bezierPathWithRoundedRect:headerRect xRadius:10.0 yRadius:10.0];
    [mdPanelColor() setFill];
    [headerCard fill];
    [mdBorderColor() setStroke];
    [headerCard setLineWidth:1.0];
    [headerCard stroke];

    NSRect contentRect = NSMakeRect(16.0, 192.0 + offset, width - 32.0, MAX(40.0, height - 278.0 - offset));
    NSBezierPath* contentCard = [NSBezierPath bezierPathWithRoundedRect:contentRect xRadius:10.0 yRadius:10.0];
    [mdPanelColor() setFill];
    [contentCard fill];
    [mdBorderColor() setStroke];
    [contentCard setLineWidth:1.0];
    [contentCard stroke];
  }
}
@end

@interface MicDropListSource : NSObject <NSTableViewDataSource, NSTableViewDelegate>
@property(nonatomic, assign) int controlID;
@property(nonatomic, assign) BOOL suppressEvents;
@property(nonatomic, strong) NSMutableArray<NSString*>* items;
@property(nonatomic, weak) NSTableView* tableView;
- (void)handleDoubleClick:(id)sender;
@end

@implementation MicDropListSource
- (instancetype)init {
  self = [super init];
  if (self != nil) {
    _items = [[NSMutableArray alloc] init];
  }
  return self;
}

- (NSInteger)numberOfRowsInTableView:(NSTableView*)tableView {
  (void)tableView;
  return (NSInteger)self.items.count;
}

- (nullable NSTableRowView*)tableView:(NSTableView*)tableView rowViewForRow:(NSInteger)row {
  (void)tableView;
  (void)row;
  return [[MicDropRowView alloc] initWithFrame:NSZeroRect];
}

- (nullable NSView*)tableView:(NSTableView*)tableView
           viewForTableColumn:(nullable NSTableColumn*)tableColumn
                          row:(NSInteger)row {
  (void)tableColumn;
  if (row < 0 || (NSUInteger)row >= self.items.count) {
    return nil;
  }
  NSUserInterfaceItemIdentifier ident = @"MicDropRowCell";
  NSTableCellView* cell = [tableView makeViewWithIdentifier:ident owner:nil];
  if (cell == nil) {
    cell = [[NSTableCellView alloc] initWithFrame:NSMakeRect(0, 0, 200, 24)];
    cell.identifier = ident;
    NSTextField* label = [NSTextField labelWithString:@""];
    label.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightRegular];
    label.textColor = mdForegroundColor();
    label.lineBreakMode = NSLineBreakByTruncatingTail;
    label.frame = NSMakeRect(8, 3, 184, 18);
    label.autoresizingMask = NSViewWidthSizable | NSViewMinYMargin | NSViewMaxYMargin;
    [cell addSubview:label];
    cell.textField = label;
  }
  cell.textField.textColor = mdForegroundColor();
  cell.textField.stringValue = self.items[(NSUInteger)row];
  return cell;
}

- (void)tableViewSelectionDidChange:(NSNotification*)notification {
  (void)notification;
  if (!self.suppressEvents) {
    goMicDropEvent(self.controlID, MD_EVENT_CHANGE);
  }
}

- (void)handleDoubleClick:(id)sender {
  (void)sender;
  NSTableView* tv = self.tableView;
  if (tv != nil && tv.isEnabled && (tv.clickedRow >= 0 || tv.selectedRow >= 0)) {
    goMicDropEvent(self.controlID, MD_EVENT_DBLCLK);
  }
}
@end

@interface MicDropControlEntry : NSObject
@property(nonatomic, assign) int controlID;
@property(nonatomic, assign) int kind;
@property(nonatomic, assign) int page;
@property(nonatomic, assign) int x;
@property(nonatomic, assign) int y;
@property(nonatomic, assign) int w;
@property(nonatomic, assign) int h;
@property(nonatomic, assign) BOOL readOnlyFlag;
@property(nonatomic, strong) NSView* view;
@property(nonatomic, strong, nullable) NSTextField* textField;
@property(nonatomic, strong, nullable) NSButton* button;
@property(nonatomic, strong, nullable) NSPopUpButton* popUp;
@property(nonatomic, strong, nullable) NSTextView* textView;
@property(nonatomic, strong, nullable) NSTableView* tableView;
@property(nonatomic, strong, nullable) MicDropListSource* listSource;
@property(nonatomic, strong, nullable) MicDropQRView* qrView;
@end

@implementation MicDropControlEntry
@end

@interface MicDropAppController : NSObject <NSApplicationDelegate, NSWindowDelegate>
@property(nonatomic, assign) BOOL headlessTest;
@property(nonatomic, assign) BOOL requestedNotifAuth;
@property(nonatomic, assign) BOOL pendingSystemTerminate;
@property(nonatomic, assign) int exitControlID;
@property(nonatomic, assign) int startControlID;
@property(nonatomic, assign) int stopControlID;
@property(nonatomic, strong, nullable) NSWindow* window;
@property(nonatomic, strong, nullable) MicDropFlippedView* contentView;
@property(nonatomic, strong, nullable) NSTimer* timer;
@property(nonatomic, strong, nullable) NSStatusItem* statusItem;
@property(nonatomic, strong, nullable) NSMenuItem* statusHeaderItem;
@property(nonatomic, strong, nullable) NSMenuItem* statusToggleItem;
@property(nonatomic, strong) NSMutableDictionary<NSNumber*, MicDropControlEntry*>* controls;
- (void)handleControlAction:(id)sender;
- (void)handlePopupAction:(id)sender;
- (void)handleTimer:(NSTimer*)timer;
- (void)handleOpenWindow:(id)sender;
- (void)handleToggleHost:(id)sender;
- (void)handleQuit:(id)sender;
- (void)completeSystemTerminate;
@end

static MicDropAppController* gApp = nil;
static int gTestTerminateApprovedCount = 0;

static NSString* gChromeAppTitle = nil;
static NSString* gChromeOK = nil;
static NSString* gChromeCancel = nil;
static NSString* gChromeConfirm = nil;
static NSString* gChromeImportTitle = nil;
static NSString* gChromeTrayOpen = nil;
static NSString* gChromeTrayStart = nil;
static NSString* gChromeTrayStop = nil;
static NSString* gChromeTrayQuit = nil;
static NSString* gChromeTrayStoppedHeader = nil;
static NSString* gChromeMenuAbout = nil;
static NSString* gChromeMenuHide = nil;
static NSString* gChromeMenuHideOthers = nil;
static NSString* gChromeMenuShowAll = nil;
static NSString* gChromeMenuQuit = nil;
static NSString* gChromeMenuEdit = nil;
static NSString* gChromeMenuCut = nil;
static NSString* gChromeMenuCopy = nil;
static NSString* gChromeMenuPaste = nil;
static NSString* gChromeMenuSelectAll = nil;
static NSString* gChromeMenuWindow = nil;
static NSString* gChromeMenuMinimize = nil;
static NSString* gChromeMenuCloseWindow = nil;

static NSString* mdChrome(NSString* value, NSString* fallback) {
  return (value != nil && value.length > 0) ? value : fallback;
}

static NSString* mdCopyCStr(const char* s) {
  if (s == NULL || s[0] == '\0') {
    return nil;
  }
  return mdString(s);
}

void md_ui_set_strings(const MdChromeStrings* s) {
  if (s == NULL) {
    return;
  }
  @autoreleasepool {
    gChromeAppTitle = mdCopyCStr(s->app_title);
    gChromeOK = mdCopyCStr(s->ok);
    gChromeCancel = mdCopyCStr(s->cancel);
    gChromeConfirm = mdCopyCStr(s->confirm);
    gChromeImportTitle = mdCopyCStr(s->import_title);
    gChromeTrayOpen = mdCopyCStr(s->tray_open);
    gChromeTrayStart = mdCopyCStr(s->tray_start);
    gChromeTrayStop = mdCopyCStr(s->tray_stop);
    gChromeTrayQuit = mdCopyCStr(s->tray_quit);
    gChromeTrayStoppedHeader = mdCopyCStr(s->tray_stopped_header);
    gChromeMenuAbout = mdCopyCStr(s->menu_about);
    gChromeMenuHide = mdCopyCStr(s->menu_hide);
    gChromeMenuHideOthers = mdCopyCStr(s->menu_hide_others);
    gChromeMenuShowAll = mdCopyCStr(s->menu_show_all);
    gChromeMenuQuit = mdCopyCStr(s->menu_quit);
    gChromeMenuEdit = mdCopyCStr(s->menu_edit);
    gChromeMenuCut = mdCopyCStr(s->menu_cut);
    gChromeMenuCopy = mdCopyCStr(s->menu_copy);
    gChromeMenuPaste = mdCopyCStr(s->menu_paste);
    gChromeMenuSelectAll = mdCopyCStr(s->menu_select_all);
    gChromeMenuWindow = mdCopyCStr(s->menu_window);
    gChromeMenuMinimize = mdCopyCStr(s->menu_minimize);
    gChromeMenuCloseWindow = mdCopyCStr(s->menu_close_window);
  }
}

static void mdPostWakeEvent(void) {
  NSEvent* wake = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
                                     location:NSMakePoint(0, 0)
                                modifierFlags:0
                                    timestamp:0
                                 windowNumber:0
                                      context:nil
                                      subtype:0
                                        data1:0
                                        data2:0];
  if (wake != nil) {
    [NSApp postEvent:wake atStart:YES];
  }
}

static void mdPostStopLoop(void) {
  [NSApp stop:nil];
  mdPostWakeEvent();
}

static void mdDismissModal(void) {
  if ([NSApp modalWindow] != nil) {
    // Use stopModalWithCode rather than abortModal: abortModal raises
    // NSAbortModalException and immediately unwinds past the caller, skipping
    // goMicDropEvent and NSTerminateLater.
    [NSApp stopModalWithCode:NSModalResponseAbort];
    mdPostWakeEvent();
  }
}

@implementation MicDropAppController
- (instancetype)init {
  self = [super init];
  if (self != nil) {
    _controls = [[NSMutableDictionary alloc] init];
    _startControlID = 100;
    _stopControlID = 101;
    _exitControlID = 107;
  }
  return self;
}

- (void)handleControlAction:(id)sender {
  if ([sender isKindOfClass:[NSControl class]]) {
    NSControl* ctrl = (NSControl*)sender;
    goMicDropEvent((int)ctrl.tag, MD_EVENT_CLICK);
  }
}

- (void)handlePopupAction:(id)sender {
  if ([sender isKindOfClass:[NSControl class]]) {
    NSControl* ctrl = (NSControl*)sender;
    goMicDropEvent((int)ctrl.tag, MD_EVENT_CHANGE);
  }
}

- (void)handleTimer:(NSTimer*)timer {
  (void)timer;
  goMicDropTick();
}

- (void)handleOpenWindow:(id)sender {
  (void)sender;
  goMicDropShow();
}

- (void)handleToggleHost:(id)sender {
  if ([sender isKindOfClass:[NSMenuItem class]]) {
    NSMenuItem* item = (NSMenuItem*)sender;
    goMicDropEvent((int)item.tag, MD_EVENT_CLICK);
  }
}

- (void)handleQuit:(id)sender {
  (void)sender;
  mdDismissModal();
  goMicDropEvent(self.exitControlID, MD_EVENT_CLICK);
}

- (void)completeSystemTerminate {
  if (!self.pendingSystemTerminate) {
    return;
  }
  self.pendingSystemTerminate = NO;
  if (self.headlessTest) {
    gTestTerminateApprovedCount += 1;
    mdPostStopLoop();
    return;
  }
  md_app_cleanup();
  [NSApp replyToApplicationShouldTerminate:YES];
}

- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication*)sender {
  (void)sender;
  self.pendingSystemTerminate = YES;
  mdDismissModal();
  goMicDropEvent(self.exitControlID, MD_EVENT_CLICK);
  return NSTerminateLater;
}

- (BOOL)applicationShouldHandleReopen:(NSApplication*)sender hasVisibleWindows:(BOOL)flag {
  (void)sender;
  if (!flag) {
    goMicDropShow();
  }
  return YES;
}

- (BOOL)windowShouldClose:(NSWindow*)sender {
  if (self.statusItem != nil) {
    [sender orderOut:nil];
    return NO;
  }
  goMicDropEvent(self.exitControlID, MD_EVENT_CLICK);
  return NO;
}
@end

static void mdSetupMainMenu(MicDropAppController* controller) {
  NSMenu* mainMenu = [[NSMenu alloc] initWithTitle:@"MainMenu"];
  NSString* appTitle = mdChrome(gChromeAppTitle, @"MicDrop");

  NSMenuItem* appMenuItem = [[NSMenuItem alloc] initWithTitle:appTitle action:nil keyEquivalent:@""];
  NSMenu* appMenu = [[NSMenu alloc] initWithTitle:appTitle];
  [appMenu addItemWithTitle:mdChrome(gChromeMenuAbout, @"About MicDrop")
                     action:@selector(orderFrontStandardAboutPanel:)
              keyEquivalent:@""];
  [appMenu addItem:[NSMenuItem separatorItem]];
  [appMenu addItemWithTitle:mdChrome(gChromeMenuHide, @"Hide MicDrop") action:@selector(hide:) keyEquivalent:@"h"];
  NSMenuItem* hideOthers = [appMenu addItemWithTitle:mdChrome(gChromeMenuHideOthers, @"Hide Others")
                                              action:@selector(hideOtherApplications:)
                                       keyEquivalent:@"h"];
  hideOthers.keyEquivalentModifierMask = NSEventModifierFlagCommand | NSEventModifierFlagOption;
  [appMenu addItemWithTitle:mdChrome(gChromeMenuShowAll, @"Show All") action:@selector(unhideAllApplications:) keyEquivalent:@""];
  [appMenu addItem:[NSMenuItem separatorItem]];
  NSMenuItem* quitItem = [[NSMenuItem alloc] initWithTitle:mdChrome(gChromeMenuQuit, @"Quit MicDrop")
                                                    action:@selector(handleQuit:)
                                             keyEquivalent:@"q"];
  quitItem.target = controller;
  [appMenu addItem:quitItem];
  appMenuItem.submenu = appMenu;
  [mainMenu addItem:appMenuItem];

  NSString* editTitle = mdChrome(gChromeMenuEdit, @"Edit");
  NSMenuItem* editMenuItem = [[NSMenuItem alloc] initWithTitle:editTitle action:nil keyEquivalent:@""];
  NSMenu* editMenu = [[NSMenu alloc] initWithTitle:editTitle];
  [editMenu addItemWithTitle:mdChrome(gChromeMenuCut, @"Cut") action:@selector(cut:) keyEquivalent:@"x"];
  [editMenu addItemWithTitle:mdChrome(gChromeMenuCopy, @"Copy") action:@selector(copy:) keyEquivalent:@"c"];
  [editMenu addItemWithTitle:mdChrome(gChromeMenuPaste, @"Paste") action:@selector(paste:) keyEquivalent:@"v"];
  [editMenu addItemWithTitle:mdChrome(gChromeMenuSelectAll, @"Select All") action:@selector(selectAll:) keyEquivalent:@"a"];
  editMenuItem.submenu = editMenu;
  [mainMenu addItem:editMenuItem];

  NSString* windowTitle = mdChrome(gChromeMenuWindow, @"Window");
  NSMenuItem* windowMenuItem = [[NSMenuItem alloc] initWithTitle:windowTitle action:nil keyEquivalent:@""];
  NSMenu* windowMenu = [[NSMenu alloc] initWithTitle:windowTitle];
  [windowMenu addItemWithTitle:mdChrome(gChromeMenuMinimize, @"Minimize") action:@selector(performMiniaturize:) keyEquivalent:@"m"];
  [windowMenu addItemWithTitle:mdChrome(gChromeMenuCloseWindow, @"Close Window") action:@selector(performClose:) keyEquivalent:@"w"];
  windowMenuItem.submenu = windowMenu;
  [mainMenu addItem:windowMenuItem];

  [NSApp setMainMenu:mainMenu];
}

static void mdSetupStatusItem(MicDropAppController* controller) {
  if (controller.headlessTest) {
    return;
  }
  NSStatusItem* item = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
  if (item == nil) {
    return;
  }
  NSString* appTitle = mdChrome(gChromeAppTitle, @"MicDrop");
  NSString* stoppedHeader = mdChrome(gChromeTrayStoppedHeader, @"MicDrop · Stopped");
  NSStatusBarButton* button = item.button;
  if (button != nil) {
    NSImage* img = [NSImage imageWithSystemSymbolName:@"mic"
                             accessibilityDescription:appTitle];
    if (img != nil) {
      [img setTemplate:YES];
      button.image = img;
    } else {
      button.title = appTitle;
    }
    button.toolTip = stoppedHeader;
  }

  NSMenu* menu = [[NSMenu alloc] initWithTitle:appTitle];
  NSMenuItem* header = [[NSMenuItem alloc] initWithTitle:stoppedHeader
                                                  action:nil
                                           keyEquivalent:@""];
  header.enabled = NO;
  [menu addItem:header];
  [menu addItem:[NSMenuItem separatorItem]];

  NSMenuItem* openItem = [[NSMenuItem alloc] initWithTitle:mdChrome(gChromeTrayOpen, @"Open MicDrop")
                                                    action:@selector(handleOpenWindow:)
                                             keyEquivalent:@""];
  openItem.target = controller;
  [menu addItem:openItem];

  NSMenuItem* toggleItem = [[NSMenuItem alloc] initWithTitle:mdChrome(gChromeTrayStart, @"Start host")
                                                      action:@selector(handleToggleHost:)
                                               keyEquivalent:@""];
  toggleItem.target = controller;
  toggleItem.tag = controller.startControlID;
  [menu addItem:toggleItem];

  [menu addItem:[NSMenuItem separatorItem]];
  NSMenuItem* quitItem = [[NSMenuItem alloc] initWithTitle:mdChrome(gChromeTrayQuit, @"Quit MicDrop")
                                                    action:@selector(handleQuit:)
                                             keyEquivalent:@""];
  quitItem.target = controller;
  [menu addItem:quitItem];

  item.menu = menu;
  controller.statusItem = item;
  controller.statusHeaderItem = header;
  controller.statusToggleItem = toggleItem;
}

int md_app_is_main_thread(void) {
  return pthread_main_np() == 1 ? 1 : 0;
}

int md_app_init(const char* window_title, int headless_test, int start_id, int stop_id, int exit_id, char* err_buf, size_t err_cap) {
  @autoreleasepool {
    if (pthread_main_np() != 1) {
      if (err_buf != NULL && err_cap > 0) {
        snprintf(err_buf, err_cap, "macOS AppKit UI must run on the main thread");
      }
      return 0;
    }
    NSApplication* app = [NSApplication sharedApplication];
    if (app == nil) {
      if (err_buf != NULL && err_cap > 0) {
        snprintf(err_buf, err_cap, "NSApplication is unavailable");
      }
      return 0;
    }
    if (headless_test) {
      [app setActivationPolicy:NSApplicationActivationPolicyProhibited];
    } else {
      [app setActivationPolicy:NSApplicationActivationPolicyRegular];
    }

    gTestTerminateApprovedCount = 0;
    MicDropAppController* controller = [[MicDropAppController alloc] init];
    controller.headlessTest = headless_test != 0;
    controller.startControlID = start_id;
    controller.stopControlID = stop_id;
    controller.exitControlID = exit_id;
    gApp = controller;
    [app setDelegate:controller];

    if (!controller.headlessTest) {
      mdSetupMainMenu(controller);
    }

    NSUInteger mask = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable |
                      NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable;
    NSRect contentRect = NSMakeRect(0, 0, 880, 720);
    NSWindow* window = [[NSWindow alloc] initWithContentRect:contentRect
                                                   styleMask:mask
                                                     backing:NSBackingStoreBuffered
                                                       defer:NO];
    if (window == nil) {
      if (err_buf != NULL && err_cap > 0) {
        snprintf(err_buf, err_cap, "cannot create macOS desktop window");
      }
      gApp = nil;
      return 0;
    }
    [window setReleasedWhenClosed:NO];
    window.title = mdString(window_title);
    window.minSize = NSMakeSize(860, 728);
    [window setContentMinSize:NSMakeSize(860, 700)];
    if (!mdHighContrast()) {
      NSAppearance* dark = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
      if (dark != nil) {
        window.appearance = dark;
      }
    }
    window.backgroundColor = mdBackgroundColor();
    window.delegate = controller;

    MicDropFlippedView* content = [[MicDropFlippedView alloc] initWithFrame:contentRect];
    content.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    window.contentView = content;
    if (!controller.headlessTest) {
      [window center];
    }

    controller.window = window;
    controller.contentView = content;
    mdSetupStatusItem(controller);

    NSTimer* timer = [NSTimer timerWithTimeInterval:0.25
                                             target:controller
                                           selector:@selector(handleTimer:)
                                           userInfo:nil
                                            repeats:YES];
    [[NSRunLoop mainRunLoop] addTimer:timer forMode:NSRunLoopCommonModes];
    [[NSRunLoop mainRunLoop] addTimer:timer forMode:NSModalPanelRunLoopMode];
    controller.timer = timer;
    return 1;
  }
}

void md_app_show_window(int activate) {
  @autoreleasepool {
    if (gApp == nil || gApp.window == nil) {
      return;
    }
    if (gApp.headlessTest) {
      [gApp.window layoutIfNeeded];
      return;
    }
    [gApp.window makeKeyAndOrderFront:nil];
    if (activate) {
      [NSApp activate];
    }
  }
}

void md_app_hide_window(void) {
  @autoreleasepool {
    if (gApp != nil && gApp.window != nil) {
      [gApp.window orderOut:nil];
    }
  }
}

void md_app_run(void) {
  @autoreleasepool {
    [NSApp run];
  }
}

void md_app_stop_loop(void) {
  @autoreleasepool {
    if (gApp != nil && gApp.pendingSystemTerminate) {
      [NSObject cancelPreviousPerformRequestsWithTarget:gApp
                                               selector:@selector(completeSystemTerminate)
                                                 object:nil];
      [gApp performSelector:@selector(completeSystemTerminate)
                 withObject:nil
                 afterDelay:0.0
                    inModes:@[ NSRunLoopCommonModes, NSModalPanelRunLoopMode ]];
      return;
    }
    mdPostStopLoop();
  }
}

void md_app_dismiss_modal(void) {
  @autoreleasepool {
    mdDismissModal();
  }
}

int md_app_pending_system_terminate(void) {
  return (gApp != nil && gApp.pendingSystemTerminate) ? 1 : 0;
}

void md_app_cleanup(void) {
  @autoreleasepool {
    if (gApp == nil) {
      return;
    }
    [NSObject cancelPreviousPerformRequestsWithTarget:gApp];
    if (gApp.timer != nil) {
      [gApp.timer invalidate];
      gApp.timer = nil;
    }
    if (gApp.statusItem != nil) {
      [[NSStatusBar systemStatusBar] removeStatusItem:gApp.statusItem];
      gApp.statusItem = nil;
    }
    if (gApp.window != nil) {
      gApp.window.delegate = nil;
      [gApp.window orderOut:nil];
      [gApp.window close];
      gApp.window = nil;
    }
    [gApp.controls removeAllObjects];
    gApp.contentView = nil;
    if ([NSApp delegate] == gApp) {
      [NSApp setDelegate:nil];
    }
    gApp = nil;
  }
}

void md_app_dispatch_wake(void) {
  @autoreleasepool {
    CFRunLoopRef mainLoop = CFRunLoopGetMain();
    if (mainLoop == NULL) {
      return;
    }
    NSArray<NSRunLoopMode>* modes = @[ NSRunLoopCommonModes, NSModalPanelRunLoopMode ];
    CFRunLoopPerformBlock(mainLoop, (__bridge CFTypeRef)modes, ^{
      @autoreleasepool {
        if (gApp != nil) {
          goMicDropTick();
        }
      }
    });
    CFRunLoopWakeUp(mainLoop);
  }
}

void md_app_wake_test(void) {
  CFRunLoopRef mainLoop = CFRunLoopGetMain();
  if (mainLoop == NULL) {
    return;
  }
  NSArray<NSRunLoopMode>* modes = @[ NSRunLoopCommonModes, NSModalPanelRunLoopMode ];
  CFRunLoopPerformBlock(mainLoop, (__bridge CFTypeRef)modes, ^{
    @autoreleasepool {
      goMicDropDrainTestQueue();
    }
  });
  CFRunLoopWakeUp(mainLoop);
}

static MicDropControlEntry* mdEntry(int controlID) {
  if (gApp == nil) {
    return nil;
  }
  return gApp.controls[@(controlID)];
}

int md_ui_add_control(int controlID, int kind, const char* title, int page, int x, int y, int w, int h) {
  @autoreleasepool {
    if (gApp == nil || gApp.contentView == nil) {
      return 0;
    }
    MicDropControlEntry* entry = [[MicDropControlEntry alloc] init];
    entry.controlID = controlID;
    entry.kind = kind;
    entry.page = page;
    entry.x = x;
    entry.y = y;
    entry.w = w;
    entry.h = h;

    NSString* text = mdString(title);
    NSRect initialFrame = NSMakeRect(0, 0, w > 0 ? w : 100, h > 0 ? h : 28);

    switch (kind) {
      case MD_KIND_TITLE:
      case MD_KIND_SECTION:
      case MD_KIND_LABEL:
      case MD_KIND_HINT:
      case MD_KIND_STATUS: {
        NSTextField* label = [NSTextField wrappingLabelWithString:text];
        label.frame = initialFrame;
        label.editable = NO;
        label.selectable = NO;
        label.bezeled = NO;
        label.drawsBackground = NO;
        if (kind == MD_KIND_TITLE) {
          label.font = [NSFont systemFontOfSize:24.0 weight:NSFontWeightSemibold];
          label.textColor = mdGoldColor();
        } else if (kind == MD_KIND_SECTION) {
          label.font = [NSFont systemFontOfSize:15.0 weight:NSFontWeightSemibold];
          label.textColor = mdForegroundColor();
        } else if (kind == MD_KIND_HINT) {
          label.font = [NSFont systemFontOfSize:12.0 weight:NSFontWeightRegular];
          label.textColor = mdMutedColor();
        } else if (kind == MD_KIND_STATUS) {
          label.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightSemibold];
          label.textColor = mdMutedColor();
        } else {
          label.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightMedium];
          label.textColor = mdForegroundColor();
        }
        entry.textField = label;
        entry.view = label;
        break;
      }
      case MD_KIND_BUTTON: {
        MicDropButton* btn = [[MicDropButton alloc] initWithFrame:initialFrame];
        [btn setButtonType:NSButtonTypeMomentaryPushIn];
        btn.title = text;
        btn.target = gApp;
        btn.action = @selector(handleControlAction:);
        btn.bezelStyle = NSBezelStyleRounded;
        btn.bordered = mdHighContrast();
        btn.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightMedium];
        btn.mdStyle = MD_STYLE_DEFAULT;
        btn.tag = controlID;
        entry.button = btn;
        entry.view = btn;
        break;
      }
      case MD_KIND_TAB: {
        MicDropButton* tab = [[MicDropButton alloc] initWithFrame:initialFrame];
        [tab setButtonType:NSButtonTypePushOnPushOff];
        tab.mdIsTab = YES;
        tab.title = text;
        tab.target = gApp;
        tab.action = @selector(handleControlAction:);
        tab.bezelStyle = NSBezelStyleRounded;
        tab.bordered = mdHighContrast();
        tab.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightMedium];
        tab.mdStyle = MD_STYLE_TAB;
        tab.tag = controlID;
        entry.button = tab;
        entry.view = tab;
        break;
      }
      case MD_KIND_CHECKBOX: {
        NSButton* cb = [NSButton checkboxWithTitle:text
                                            target:gApp
                                            action:@selector(handleControlAction:)];
        cb.frame = initialFrame;
        cb.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightRegular];
        cb.tag = controlID;
        entry.button = cb;
        entry.view = cb;
        break;
      }
      case MD_KIND_POPUP: {
        NSPopUpButton* popup = [[NSPopUpButton alloc] initWithFrame:initialFrame pullsDown:NO];
        popup.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightRegular];
        popup.target = gApp;
        popup.action = @selector(handlePopupAction:);
        popup.tag = controlID;
        entry.popUp = popup;
        entry.view = popup;
        break;
      }
      case MD_KIND_EDIT: {
        NSTextField* tf = [[NSTextField alloc] initWithFrame:initialFrame];
        tf.stringValue = text;
        tf.font = [NSFont systemFontOfSize:13.0 weight:NSFontWeightRegular];
        tf.editable = YES;
        tf.selectable = YES;
        tf.bezeled = YES;
        tf.bezelStyle = NSTextFieldSquareBezel;
        tf.drawsBackground = YES;
        tf.backgroundColor = mdInputColor();
        tf.textColor = mdForegroundColor();
        tf.usesSingleLineMode = YES;
        tf.tag = controlID;
        entry.textField = tf;
        entry.view = tf;
        break;
      }
      case MD_KIND_MULTILINE: {
        NSScrollView* scroll = [[NSScrollView alloc] initWithFrame:initialFrame];
        scroll.hasVerticalScroller = YES;
        scroll.hasHorizontalScroller = NO;
        scroll.autohidesScrollers = YES;
        scroll.scrollerStyle = NSScrollerStyleOverlay;
        scroll.drawsBackground = YES;
        scroll.backgroundColor = mdInputColor();
        if (mdHighContrast()) {
          scroll.borderType = NSLineBorder;
        } else {
          scroll.borderType = NSNoBorder;
          scroll.wantsLayer = YES;
          scroll.layer.cornerRadius = 6.0;
          scroll.layer.borderWidth = 1.0;
          scroll.layer.borderColor = mdBorderColor().CGColor;
          scroll.layer.masksToBounds = YES;
        }

        NSTextView* tv = [[NSTextView alloc] initWithFrame:NSMakeRect(0, 0, initialFrame.size.width, initialFrame.size.height)];
        tv.minSize = NSMakeSize(0.0, initialFrame.size.height);
        tv.maxSize = NSMakeSize(FLT_MAX, FLT_MAX);
        tv.verticallyResizable = YES;
        tv.horizontallyResizable = NO;
        tv.autoresizingMask = NSViewWidthSizable;
        tv.textContainer.containerSize = NSMakeSize(initialFrame.size.width, FLT_MAX);
        tv.textContainer.widthTracksTextView = YES;
        tv.textContainerInset = NSMakeSize(8.0, 8.0);
        tv.editable = NO;
        tv.selectable = YES;
        tv.richText = NO;
        tv.drawsBackground = YES;
        tv.backgroundColor = mdInputColor();
        tv.textColor = mdMutedColor();
        tv.font = [NSFont systemFontOfSize:12.5 weight:NSFontWeightRegular];
        tv.string = text;
        scroll.documentView = tv;

        entry.readOnlyFlag = YES;
        entry.textView = tv;
        entry.view = scroll;
        break;
      }
      case MD_KIND_LIST: {
        NSScrollView* scroll = [[NSScrollView alloc] initWithFrame:initialFrame];
        scroll.hasVerticalScroller = YES;
        scroll.hasHorizontalScroller = NO;
        scroll.autohidesScrollers = YES;
        scroll.scrollerStyle = NSScrollerStyleOverlay;
        scroll.drawsBackground = YES;
        scroll.backgroundColor = mdInputColor();
        if (mdHighContrast()) {
          scroll.borderType = NSLineBorder;
        } else {
          scroll.borderType = NSNoBorder;
          scroll.wantsLayer = YES;
          scroll.layer.cornerRadius = 6.0;
          scroll.layer.borderWidth = 1.0;
          scroll.layer.borderColor = mdBorderColor().CGColor;
          scroll.layer.masksToBounds = YES;
        }

        NSTableView* table = [[NSTableView alloc] initWithFrame:initialFrame];
        table.headerView = nil;
        table.rowHeight = 25.0;
        table.intercellSpacing = NSMakeSize(0.0, 0.0);
        table.style = NSTableViewStylePlain;
        table.backgroundColor = mdInputColor();
        table.allowsEmptySelection = YES;
        table.allowsMultipleSelection = NO;
        table.columnAutoresizingStyle = NSTableViewUniformColumnAutoresizingStyle;

        NSTableColumn* col = [[NSTableColumn alloc] initWithIdentifier:@"MainColumn"];
        col.width = initialFrame.size.width;
        col.resizingMask = NSTableColumnAutoresizingMask;
        [table addTableColumn:col];

        MicDropListSource* source = [[MicDropListSource alloc] init];
        source.controlID = controlID;
        source.tableView = table;
        table.dataSource = source;
        table.delegate = source;
        table.target = source;
        table.doubleAction = @selector(handleDoubleClick:);
        scroll.documentView = table;

        entry.tableView = table;
        entry.listSource = source;
        entry.view = scroll;
        break;
      }
      case MD_KIND_STORE_QR:
      case MD_KIND_QR: {
        MicDropQRView* qr = [[MicDropQRView alloc] initWithFrame:initialFrame];
        qr.placeholder = text;
        entry.qrView = qr;
        entry.view = qr;
        break;
      }
      default:
        return 0;
    }

    [gApp.contentView addSubview:entry.view];
    gApp.controls[@(controlID)] = entry;
    return 1;
  }
}

void md_ui_layout(void) {
  @autoreleasepool {
    if (gApp == nil || gApp.contentView == nil) {
      return;
    }
    NSRect bounds = gApp.contentView.bounds;
    int width = (int)bounds.size.width;
    int height = (int)bounds.size.height;
    int offset = gApp.contentView.bannerOffset > 0 ? gApp.contentView.bannerOffset : 0;
    for (MicDropControlEntry* entry in [gApp.controls objectEnumerator]) {
      int x = entry.x;
      int y = entry.y;
      int w = entry.w;
      int h = entry.h;
      if (x < 0) {
        x = width + x;
      }
      if (y < 0) {
        y = height + y;
      } else if (entry.page != -2) {
        y += offset;
      }
      if (w < 0) {
        w = width - x + w;
      }
      if (w < 1) {
        w = 1;
      }
      entry.view.frame = NSMakeRect((CGFloat)x, (CGFloat)y, (CGFloat)w, (CGFloat)h);
      if (entry.tableView != nil && entry.tableView.tableColumns.count > 0) {
        CGFloat colW = (CGFloat)w;
        if (colW < 40.0) {
          colW = 40.0;
        }
        entry.tableView.tableColumns[0].width = colW;
      }
    }
    [gApp.contentView setNeedsDisplay:YES];
  }
}

void md_ui_select_page(int page) {
  @autoreleasepool {
    if (gApp == nil) {
      return;
    }
    BOOL bannerVisible = (gApp.contentView != nil && gApp.contentView.bannerOffset > 0);
    for (MicDropControlEntry* entry in [gApp.controls objectEnumerator]) {
      BOOL show = NO;
      if (entry.page == -2) {
        show = bannerVisible;
      } else {
        show = (entry.page < 0 || entry.page == page);
      }
      entry.view.hidden = !show;
    }
    [gApp.contentView setNeedsDisplay:YES];
  }
}

void md_ui_set_banner_offset(int offset) {
  @autoreleasepool {
    if (gApp == nil || gApp.contentView == nil) {
      return;
    }
    int clamped = offset > 0 ? offset : 0;
    gApp.contentView.bannerOffset = clamped;
    for (MicDropControlEntry* entry in [gApp.controls objectEnumerator]) {
      if (entry.page == -2) {
        entry.view.hidden = (clamped <= 0);
      }
    }
    md_ui_layout();
  }
}

void md_ui_set_visible(int controlID, int visible) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil) {
      entry.view.hidden = (visible == 0);
    }
  }
}

void md_ui_set_button_style(int controlID, int style) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil && [entry.button isKindOfClass:[MicDropButton class]]) {
      ((MicDropButton*)entry.button).mdStyle = style;
    }
  }
}

void md_ui_set_status_tone(int controlID, int tone) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil || entry.textField == nil) {
      return;
    }
    switch (tone) {
      case MD_TONE_CONNECTED:
        entry.textField.textColor = mdConnectedColor();
        break;
      case MD_TONE_READY:
        entry.textField.textColor = mdGoldColor();
        break;
      case MD_TONE_ATTENTION:
        entry.textField.textColor = mdAttentionColor();
        break;
      default:
        entry.textField.textColor = mdMutedColor();
        break;
    }
  }
}

void md_ui_set_text(int controlID, const char* text) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil) {
      return;
    }
    NSString* s = mdString(text);
    if (entry.textField != nil) {
      entry.textField.stringValue = s;
    } else if (entry.button != nil) {
      entry.button.title = s;
    } else if (entry.textView != nil) {
      entry.textView.string = s;
    } else if (entry.qrView != nil) {
      entry.qrView.placeholder = s;
      [entry.qrView setNeedsDisplay:YES];
    }
  }
}

char* md_ui_copy_text(int controlID) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil) {
      return mdDupUTF8(@"");
    }
    if (entry.textField != nil) {
      return mdDupUTF8(entry.textField.stringValue);
    }
    if (entry.button != nil) {
      return mdDupUTF8(entry.button.title);
    }
    if (entry.textView != nil) {
      return mdDupUTF8(entry.textView.string);
    }
    if (entry.qrView != nil) {
      return mdDupUTF8(entry.qrView.placeholder);
    }
    return mdDupUTF8(@"");
  }
}

void md_ui_set_enabled(int controlID, int enabled) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil) {
      return;
    }
    BOOL flag = enabled != 0;
    if ([entry.view isKindOfClass:[NSControl class]]) {
      [(NSControl*)entry.view setEnabled:flag];
    } else if (entry.tableView != nil) {
      entry.tableView.enabled = flag;
      entry.view.alphaValue = flag ? 1.0 : 0.6;
    }
  }
}

int md_ui_is_enabled(int controlID) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil) {
      return 0;
    }
    if ([entry.view isKindOfClass:[NSControl class]]) {
      return [(NSControl*)entry.view isEnabled] ? 1 : 0;
    }
    if (entry.tableView != nil) {
      return entry.tableView.isEnabled ? 1 : 0;
    }
    return 1;
  }
}

void md_ui_set_readonly(int controlID, int readonly_flag) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil) {
      return;
    }
    BOOL ro = readonly_flag != 0;
    entry.readOnlyFlag = ro;
    if (entry.textField != nil) {
      if (entry.textField.isEditable == !ro) {
        return;
      }
      entry.textField.editable = !ro;
      entry.textField.selectable = YES;
      entry.textField.alphaValue = ro ? 0.72 : 1.0;
    } else if (entry.textView != nil) {
      entry.textView.editable = !ro;
      entry.textView.selectable = YES;
    }
  }
}

int md_ui_is_readonly(int controlID) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil) {
      return 0;
    }
    if (entry.textField != nil) {
      return entry.textField.isEditable ? 0 : 1;
    }
    return entry.readOnlyFlag ? 1 : 0;
  }
}

void md_ui_set_checked(int controlID, int checked) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil && entry.button != nil) {
      entry.button.state = checked != 0 ? NSControlStateValueOn : NSControlStateValueOff;
    }
  }
}

int md_ui_is_checked(int controlID) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil && entry.button != nil) {
      return entry.button.state == NSControlStateValueOn ? 1 : 0;
    }
    return 0;
  }
}

void md_ui_set_max_length(int controlID, int max_len) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil && entry.textField != nil && max_len > 0) {
      MicDropMaxLengthFormatter* fmt = [[MicDropMaxLengthFormatter alloc] init];
      fmt.maxLength = (NSUInteger)max_len;
      entry.textField.formatter = fmt;
    }
  }
}

void md_ui_set_popup_items(int controlID, char** items, int count, int selected) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil || entry.popUp == nil) {
      return;
    }
    NSMenu* menu = entry.popUp.menu;
    [menu removeAllItems];
    for (int i = 0; i < count; i++) {
      NSMenuItem* item = [[NSMenuItem alloc] initWithTitle:mdString(items[i])
                                                    action:nil
                                             keyEquivalent:@""];
      [menu addItem:item];
    }
    if (selected >= 0 && selected < count) {
      [entry.popUp selectItemAtIndex:selected];
    } else if (count == 0) {
      [entry.popUp selectItem:nil];
    }
  }
}

int md_ui_popup_selected(int controlID) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil && entry.popUp != nil) {
      return (int)entry.popUp.indexOfSelectedItem;
    }
    return -1;
  }
}

int md_ui_popup_count(int controlID) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil && entry.popUp != nil) {
      return (int)entry.popUp.numberOfItems;
    }
    return 0;
  }
}

int md_ui_popup_find_exact(int controlID, const char* title) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil || entry.popUp == nil) {
      return -1;
    }
    NSString* target = mdString(title);
    NSArray<NSMenuItem*>* items = entry.popUp.itemArray;
    for (NSUInteger i = 0; i < items.count; i++) {
      if ([items[i].title isEqualToString:target]) {
        return (int)i;
      }
    }
    return -1;
  }
}

void md_ui_set_list_items(int controlID, char** items, int count, int selected, int reveal) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil || entry.listSource == nil || entry.tableView == nil) {
      return;
    }
    entry.listSource.suppressEvents = YES;
    [entry.listSource.items removeAllObjects];
    for (int i = 0; i < count; i++) {
      [entry.listSource.items addObject:mdString(items[i])];
    }
    [entry.tableView reloadData];
    if (selected >= 0 && selected < count) {
      NSIndexSet* indexes = [NSIndexSet indexSetWithIndex:(NSUInteger)selected];
      [entry.tableView selectRowIndexes:indexes byExtendingSelection:NO];
      if (reveal) {
        [entry.tableView scrollRowToVisible:selected];
      }
    } else {
      [entry.tableView deselectAll:nil];
    }
    entry.listSource.suppressEvents = NO;
  }
}

int md_ui_list_selected(int controlID) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil && entry.tableView != nil) {
      return (int)entry.tableView.selectedRow;
    }
    return -1;
  }
}

void md_ui_list_select(int controlID, int selected) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil || entry.tableView == nil || entry.listSource == nil) {
      return;
    }
    entry.listSource.suppressEvents = YES;
    if (selected >= 0 && (NSUInteger)selected < entry.listSource.items.count) {
      [entry.tableView selectRowIndexes:[NSIndexSet indexSetWithIndex:(NSUInteger)selected]
                   byExtendingSelection:NO];
    } else {
      [entry.tableView deselectAll:nil];
    }
    entry.listSource.suppressEvents = NO;
  }
}

void md_ui_set_store_qr(int id, const uint8_t* rgba, int size_px) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(id);
    if (entry.kind == MD_KIND_STORE_QR) {
      [entry.qrView setRGBAData:rgba size:size_px];
    }
  }
}

void md_ui_set_qr_rgba(const uint8_t* rgba, int size_px) {
  @autoreleasepool {
    if (gApp == nil) {
      return;
    }
    for (MicDropControlEntry* entry in [gApp.controls objectEnumerator]) {
      if (entry.kind == MD_KIND_QR) {
        [entry.qrView setRGBAData:rgba size:size_px];
      }
    }
  }
}

void md_ui_update_tray(const char* status, int running, int connected) {
  @autoreleasepool {
    if (gApp == nil || gApp.statusItem == nil) {
      return;
    }
    NSString* statusText = mdString(status);
    NSStatusBarButton* button = gApp.statusItem.button;
    if (button != nil) {
      button.toolTip = statusText;
      NSString* symbolName = @"mic";
      if (connected != 0) {
        symbolName = @"waveform";
      } else if (running != 0) {
        symbolName = @"mic.fill";
      }
      NSImage* img = [NSImage imageWithSystemSymbolName:symbolName
                               accessibilityDescription:statusText];
      if (img != nil) {
        [img setTemplate:YES];
        button.image = img;
        button.title = @"";
      } else {
        button.title = mdChrome(gChromeAppTitle, @"MicDrop");
      }
    }
    if (gApp.statusHeaderItem != nil) {
      gApp.statusHeaderItem.title = statusText;
    }
    if (gApp.statusToggleItem != nil) {
      if (running != 0) {
        gApp.statusToggleItem.title = mdChrome(gChromeTrayStop, @"Stop host");
        gApp.statusToggleItem.tag = gApp.stopControlID;
      } else {
        gApp.statusToggleItem.title = mdChrome(gChromeTrayStart, @"Start host");
        gApp.statusToggleItem.tag = gApp.startControlID;
      }
    }
  }
}

void md_ui_notify(const char* title, const char* body, int warning) {
  (void)warning;
  @autoreleasepool {
    if (gApp == nil || gApp.headlessTest) {
      return;
    }
    NSString* bundleID = [[NSBundle mainBundle] bundleIdentifier];
    if (bundleID == nil || bundleID.length == 0) {
      return;
    }
    NSString* nTitle = mdString(title);
    NSString* nBody = mdString(body);
    @try {
      UNUserNotificationCenter* center = [UNUserNotificationCenter currentNotificationCenter];
      if (!gApp.requestedNotifAuth) {
        gApp.requestedNotifAuth = YES;
        [center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
                              completionHandler:^(BOOL granted, NSError* _Nullable error) {
                                (void)granted;
                                (void)error;
                              }];
      }
      UNMutableNotificationContent* content = [[UNMutableNotificationContent alloc] init];
      content.title = nTitle;
      content.body = nBody;
      UNNotificationRequest* req =
          [UNNotificationRequest requestWithIdentifier:[[NSUUID UUID] UUIDString]
                                               content:content
                                               trigger:nil];
      [center addNotificationRequest:req
               withCompletionHandler:^(NSError* _Nullable error) {
                 (void)error;
               }];
    } @catch (NSException* exception) {
      (void)exception;
    }
  }
}

void md_ui_show_error(const char* message) {
  @autoreleasepool {
    if (gApp != nil && gApp.headlessTest) {
      return;
    }
    if ([NSApplication sharedApplication] == nil) {
      return;
    }
    NSAlert* alert = [[NSAlert alloc] init];
    alert.alertStyle = NSAlertStyleWarning;
    alert.messageText = mdChrome(gChromeAppTitle, @"MicDrop");
    alert.informativeText = mdString(message);
    [alert addButtonWithTitle:mdChrome(gChromeOK, @"OK")];
    [alert runModal];
  }
}

void md_ui_show_info(const char* title, const char* message) {
  @autoreleasepool {
    if (gApp != nil && gApp.headlessTest) {
      return;
    }
    NSAlert* alert = [[NSAlert alloc] init];
    alert.alertStyle = NSAlertStyleInformational;
    alert.messageText = mdString(title);
    alert.informativeText = mdString(message);
    [alert addButtonWithTitle:mdChrome(gChromeOK, @"OK")];
    [alert runModal];
  }
}

int md_ui_confirm(const char* message) {
  @autoreleasepool {
    if (gApp != nil && gApp.headlessTest) {
      return 0;
    }
    NSAlert* alert = [[NSAlert alloc] init];
    alert.alertStyle = NSAlertStyleWarning;
    alert.messageText = mdChrome(gChromeAppTitle, @"MicDrop");
    alert.informativeText = mdString(message);
    [alert addButtonWithTitle:mdChrome(gChromeConfirm, @"Confirm")];
    [alert addButtonWithTitle:mdChrome(gChromeCancel, @"Cancel")];
    NSArray<NSButton*>* buttons = alert.buttons;
    if (buttons.count >= 2) {
      buttons[0].keyEquivalent = @"";
      buttons[1].keyEquivalent = @"\r";
    }
    return [alert runModal] == NSAlertFirstButtonReturn ? 1 : 0;
  }
}

char* md_ui_choose_json_file(void) {
  @autoreleasepool {
    if (gApp != nil && gApp.headlessTest) {
      return NULL;
    }
    NSOpenPanel* panel = [NSOpenPanel openPanel];
    panel.title = mdChrome(gChromeImportTitle, @"Import private MicDrop remote configuration");
    panel.canChooseFiles = YES;
    panel.canChooseDirectories = NO;
    panel.allowsMultipleSelection = NO;
    panel.treatsFilePackagesAsDirectories = NO;
    if (UTTypeJSON != nil) {
      panel.allowedContentTypes = @[ UTTypeJSON ];
    }
    if ([panel runModal] == NSModalResponseOK && panel.URL != nil && panel.URL.isFileURL) {
      return mdDupUTF8(panel.URL.path);
    }
    return NULL;
  }
}

int md_ui_copy_clipboard(const char* text) {
  @autoreleasepool {
    NSPasteboard* pb = [NSPasteboard generalPasteboard];
    if (pb == nil) {
      return 0;
    }
    // Keep pairing secrets and remote tokens local and concealed from Universal Clipboard / history managers.
    [pb prepareForNewContentsWithOptions:NSPasteboardContentsCurrentHostOnly];
    NSPasteboardItem* item = [[NSPasteboardItem alloc] init];
    if (![item setString:mdString(text) forType:NSPasteboardTypeString]) {
      return 0;
    }
    NSData* empty = [NSData data];
    [item setData:empty forType:@"org.nspasteboard.TransientType"];
    [item setData:empty forType:@"org.nspasteboard.ConcealedType"];
    return [pb writeObjects:@[ item ]] ? 1 : 0;
  }
}

int md_ui_open_path(const char* path) {
  @autoreleasepool {
    NSURL* url = [NSURL fileURLWithPath:mdString(path)];
    if (url == nil) {
      return 0;
    }
    return [[NSWorkspace sharedWorkspace] openURL:url] ? 1 : 0;
  }
}

int md_ui_open_url(const char* url) {
  @autoreleasepool {
    if (url == NULL || strncmp(url, "https://", 8) != 0) {
      return 0;
    }
    NSURL* target = [NSURL URLWithString:mdString(url)];
    if (target == nil || ![target.scheme isEqualToString:@"https"]) {
      return 0;
    }
    return [[NSWorkspace sharedWorkspace] openURL:target] ? 1 : 0;
  }
}

int md_ui_open_firewall_settings(void) {
  @autoreleasepool {
    NSURL* firewallURL = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.Network-Settings.extension"];
    if (firewallURL != nil && [[NSWorkspace sharedWorkspace] openURL:firewallURL]) {
      return 1;
    }
    NSURL* settingsApp = [NSURL fileURLWithPath:@"/System/Applications/System Settings.app"];
    if (settingsApp != nil && [[NSWorkspace sharedWorkspace] openURL:settingsApp]) {
      return 1;
    }
    return 0;
  }
}

int md_ui_control_visible_for_test(int id) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(id);
    return entry.view != nil && !entry.view.hidden;
  }
}

int md_ui_selected_row_visible_for_test(int id) {
  @autoreleasepool {
    [gApp.contentView layoutSubtreeIfNeeded];
    NSTableView* table = mdEntry(id).tableView;
    if (table == nil || table.selectedRow < 0 || !md_ui_control_visible_for_test(id)) {
      return 0;
    }
    NSRect row = [table rectOfRow:table.selectedRow];
    NSRect view = table.enclosingScrollView.documentVisibleRect;
    return NSHeight(row) > 0 && NSMinY(row) >= NSMinY(view) && NSMaxY(row) <= NSMaxY(view);
  }
}

int md_ui_check_bounds(int controlID, int* out_x, int* out_y, int* out_w, int* out_h, int* win_w, int* win_h) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil || gApp == nil || gApp.contentView == nil) {
      return 0;
    }
    NSRect frame = entry.view.frame;
    NSRect client = gApp.contentView.bounds;
    if (out_x != NULL) *out_x = (int)frame.origin.x;
    if (out_y != NULL) *out_y = (int)frame.origin.y;
    if (out_w != NULL) *out_w = (int)frame.size.width;
    if (out_h != NULL) *out_h = (int)frame.size.height;
    if (win_w != NULL) *win_w = (int)client.size.width;
    if (win_h != NULL) *win_h = (int)client.size.height;
    return 1;
  }
}

int md_ui_capture_png(const char* out_path) {
  @autoreleasepool {
    if (gApp == nil || gApp.contentView == nil || out_path == NULL) {
      return 0;
    }
    [gApp.contentView layoutSubtreeIfNeeded];
    NSRect bounds = gApp.contentView.bounds;
    if (bounds.size.width < 1.0 || bounds.size.height < 1.0) {
      return 0;
    }
    NSBitmapImageRep* rep = [gApp.contentView bitmapImageRepForCachingDisplayInRect:bounds];
    if (rep == nil) {
      return 0;
    }
    [gApp.contentView cacheDisplayInRect:bounds toBitmapImageRep:rep];
    NSData* png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
    if (png == nil || png.length == 0) {
      return 0;
    }
    return [png writeToFile:mdString(out_path) atomically:YES] ? 1 : 0;
  }
}

void md_ui_trigger(int controlID, int event_kind) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry != nil && (entry.kind == MD_KIND_CHECKBOX || entry.kind == MD_KIND_TAB) &&
        event_kind == MD_EVENT_CLICK && entry.button != nil) {
      if (!entry.button.isEnabled) {
        return;
      }
      entry.button.state =
          (entry.button.state == NSControlStateValueOn) ? NSControlStateValueOff : NSControlStateValueOn;
    }
    goMicDropEvent(controlID, event_kind);
  }
}

int md_ui_request_terminate_for_test(void) {
  @autoreleasepool {
    if (gApp == nil) {
      return -1;
    }
    return (int)[gApp applicationShouldTerminate:NSApp];
  }
}

static NSWindow* mdCreateTestModalWindow(void) {
  NSWindow* modal = [[NSWindow alloc]
      initWithContentRect:NSMakeRect(0, 0, 220, 100)
                styleMask:NSWindowStyleMaskTitled
                  backing:NSBackingStoreBuffered
                    defer:NO];
  modal.releasedWhenClosed = NO;
  return modal;
}

int md_ui_run_modal_terminate_for_test(int* out_modal_result) {
  @autoreleasepool {
    if (gApp == nil) {
      return -1;
    }
    NSWindow* modal = mdCreateTestModalWindow();
    __block int reply = -1;
    CFRunLoopRef mainLoop = CFRunLoopGetMain();
    NSArray<NSRunLoopMode>* modes = @[ NSModalPanelRunLoopMode ];
    CFRunLoopPerformBlock(mainLoop, (__bridge CFTypeRef)modes, ^{
      @autoreleasepool {
        if (gApp != nil) {
          reply = (int)[gApp applicationShouldTerminate:NSApp];
        }
      }
    });
    CFRunLoopWakeUp(mainLoop);
    NSModalResponse modalResult = [NSApp runModalForWindow:modal];
    [modal orderOut:nil];
    [modal close];
    if (out_modal_result != NULL) {
      *out_modal_result = (int)modalResult;
    }
    return reply;
  }
}

int md_ui_run_modal_quit_for_test(int* out_modal_result) {
  @autoreleasepool {
    if (gApp == nil) {
      return 0;
    }
    NSWindow* modal = mdCreateTestModalWindow();
    __block int returned = 0;
    CFRunLoopRef mainLoop = CFRunLoopGetMain();
    NSArray<NSRunLoopMode>* modes = @[ NSModalPanelRunLoopMode ];
    CFRunLoopPerformBlock(mainLoop, (__bridge CFTypeRef)modes, ^{
      @autoreleasepool {
        if (gApp != nil) {
          [gApp handleQuit:nil];
          returned = 1;
        }
      }
    });
    CFRunLoopWakeUp(mainLoop);
    NSModalResponse modalResult = [NSApp runModalForWindow:modal];
    [modal orderOut:nil];
    [modal close];
    if (out_modal_result != NULL) {
      *out_modal_result = (int)modalResult;
    }
    return returned;
  }
}

int md_ui_terminate_approved_count_for_test(void) {
  return gTestTerminateApprovedCount;
}

int md_ui_tab_accessibility_for_test(int controlID, int* out_is_tab_role, int* out_selected, int* out_value) {
  @autoreleasepool {
    MicDropControlEntry* entry = mdEntry(controlID);
    if (entry == nil || entry.button == nil) {
      return 0;
    }
    NSButton* btn = entry.button;
    BOOL isTabRole = [[btn accessibilityRole] isEqualToString:NSAccessibilityRadioButtonRole] &&
                     [[btn accessibilitySubrole] isEqualToString:NSAccessibilityTabButtonSubrole];
    BOOL selected = [btn isAccessibilitySelected];
    id value = [btn accessibilityValue];
    int intVal = [value isKindOfClass:[NSNumber class]] ? [(NSNumber*)value intValue] : -1;
    if (out_is_tab_role != NULL) *out_is_tab_role = isTabRole ? 1 : 0;
    if (out_selected != NULL) *out_selected = selected ? 1 : 0;
    if (out_value != NULL) *out_value = intVal;
    return 1;
  }
}

#endif
