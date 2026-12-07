package app

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa

#import <Cocoa/Cocoa.h>
#include <stdlib.h>

// Wails' tray label is one line in the menu bar font; the item is drawn here instead, as one
// template image: the cat with a mode badge; the speed is the button's title.
static NSImage *trayIcon;

static void setTray(void *item, const void *icon, int iconLen, const char *badge, bool dim, const char *up, const char *down) {
	@autoreleasepool { // called from a Go thread, which has no pool of its own
	if (!trayIcon) {
		trayIcon = [[NSImage alloc] initWithData:[NSData dataWithBytes:icon length:iconLen]];
	}
	NSString *b = badge ? @(badge) : nil, *u = up ? @(up) : nil, *d = down ? @(down) : nil;
	// on the run loop, not the main queue: the open menu runs inside a main-queue block (Wails'
	// showMenu), and the queue doesn't drain again until it closes
	CFRunLoopPerformBlock(CFRunLoopGetMain(), kCFRunLoopCommonModes, ^{
		NSStatusBarButton *button = ((NSStatusItem *)item).button;
		CGFloat h = NSStatusBar.systemStatusBar.thickness, px = NSScreen.mainScreen.backingScaleFactor;
		CGFloat (^snap)(CGFloat) = ^CGFloat(CGFloat v) { return round(v * px) / px; };
		// the cat a step under the bar's height, its ink ~17pt on a 24pt bar: as tall as WeChat's beside it
		// measured on screen: centred by the image the cat's ears read ~1pt high beside its neighbours
		CGFloat s = round(h * 0.85), y0 = round((h - s) / 2) - 1;
		CGFloat catW = round(s * trayIcon.size.width / trayIcon.size.height);
		// the mode as a Surge-style badge: a rounded square at the cat's lower right, letter knocked out
		NSFont *bf = [NSFont systemFontOfSize:round(s * 0.39) * 0.75 weight:NSFontWeightHeavy];
		NSDictionary *ba = @{NSFontAttributeName: bf};
		CGFloat side = round(s * 0.39), iconW = b ? catW + round(s * 0.2) : catW; // Surge-sized
		NSRect box = NSMakeRect(iconW - side, y0 + round(s * 0.1), side, side);
		NSImage *img = [NSImage imageWithSize:NSMakeSize(iconW, h) flipped:NO drawingHandler:^BOOL(NSRect r) {
			CGContextRef cg = NSGraphicsContext.currentContext.CGContext;
			CGContextBeginTransparencyLayer(cg, NULL);
			[trayIcon drawInRect:NSMakeRect(0, y0, catW, s)];
			if (b) {
				NSGraphicsContext *ctx = NSGraphicsContext.currentContext;
				ctx.compositingOperation = NSCompositingOperationClear; // a gap between badge and cat
				[[NSBezierPath bezierPathWithRoundedRect:NSInsetRect(box, -1.2, -1.2) xRadius:3 yRadius:3] fill];
				ctx.compositingOperation = NSCompositingOperationSourceOver;
				[NSColor.blackColor set];
				[[NSBezierPath bezierPathWithRoundedRect:box xRadius:2 yRadius:2] fill];
				NSRect ink = [b boundingRectWithSize:NSZeroSize options:NSStringDrawingUsesDeviceMetrics attributes:ba];
				ctx.compositingOperation = NSCompositingOperationDestinationOut;
				// measured on screen: centring by ink bounds still leaves the letter 0.5pt high
				[b drawAtPoint:NSMakePoint(snap(NSMidX(box) - NSMidX(ink)), snap(NSMidY(box) - NSMidY(ink) - 0.5) + bf.descender) withAttributes:ba];
			}
			CGContextEndTransparencyLayer(cg);
			return YES;
		}];
		img.template = YES;
		button.appearsDisabled = dim; // grey while nothing is captured
		button.imageScaling = NSImageScaleNone;
		button.image = img;
		button.imagePosition = NSImageLeft;
		if (!u) {
			button.title = @"";
			return;
		}
		// the speed is the button's own two-line title, so it renders like other menu bar text
		NSMutableParagraphStyle *p = [[NSMutableParagraphStyle new] autorelease];
		p.alignment = NSTextAlignmentRight;
		p.minimumLineHeight = p.maximumLineHeight = 9;
		button.attributedTitle = [[[NSAttributedString alloc] initWithString:[NSString stringWithFormat:@"%@\n%@", u, d] attributes:@{
			// no colour: an explicit one is resolved in the app's appearance (black), not the menu
			// bar's, and can't follow an inactive screen; left alone the title is drawn like any
			// other menu bar text, and appearsDisabled greys it with the cat
			NSFontAttributeName: [NSFont monospacedDigitSystemFontOfSize:9 weight:NSFontWeightMedium],
			NSParagraphStyleAttributeName: p,
			NSBaselineOffsetAttributeName: @(-4), // the button sits a two-line title high; centre it on the bar
		}] autorelease];
	});
	CFRunLoopWakeUp(CFRunLoopGetMain());
	}
}

// DetailItemView draws a menu item that carries something on its right, as Surge's menu does: an
// optional app icon, the title, then grey text (a group's node, a process's speed), or a
// coloured dot and text (a state, network quality), right-aligned up to a small gap before the submenu arrow.
// NSMenu can't lay that out itself (a title's text stops short of the arrow by the key-equivalent
// column), so these items are drawn whole; the rest of the menu stays native.
@interface DetailItemView : NSView
@property (copy) NSString *label, *detail; // detail: "text", or "\x02color|text" for a dot and text
@property (retain) NSImage *icon;
@property BOOL header; // a section title: small, grey, with room above
@end

static const CGFloat kInset = 5;      // the highlight's inset from the menu edge
static const CGFloat kTitleX = 16;    // where native titles start in this menu with no state column
static const CGFloat kStateW = 14;    // the state column AppKit adds once any item is checked (measured)
static const CGFloat kMinW = 240;     // the menu no narrower than this: room for the details
static const CGFloat kItemH = 22;
static const CGFloat kHeaderH = 32;   // a section title, with its breathing room above
static const CGFloat kDotW = 13;      // a state dot and its gap before the text

static NSFont *menuFont(void) { return [NSFont menuFontOfSize:0]; }
static NSFont *monoFont(void) { return [NSFont monospacedDigitSystemFontOfSize:menuFont().pointSize - 1 weight:NSFontWeightRegular]; } // a node, a speed: a step below titles

@implementation DetailItemView
- (BOOL)isFlipped { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)e { return YES; }

- (BOOL)dot { return [self.detail hasPrefix:@"\x02"]; }
- (NSString *)dotText { return [[self.detail componentsSeparatedByString:@"|"] lastObject]; }
- (NSColor *)dotColor {
	NSString *c = [[self.detail substringFromIndex:1] componentsSeparatedByString:@"|"].firstObject;
	NSDictionary *colors = @{@"accent": NSColor.systemBlueColor, @"good": NSColor.systemGreenColor,
		@"warn": NSColor.systemOrangeColor, @"bad": NSColor.systemRedColor};
	return colors[c] ?: NSColor.systemGrayColor;
}
- (CGFloat)detailWidth {
	if (!self.detail.length) return 0;
	if (self.dot) return ceil([self.dotText sizeWithAttributes:@{NSFontAttributeName: monoFont()}].width) + kDotW;
	return ceil([self.detail sizeWithAttributes:@{NSFontAttributeName: monoFont()}].width);
}
// titleX follows the native titles: AppKit shows the state column only while some item is checked
- (CGFloat)titleX {
	for (NSMenuItem *i in self.enclosingMenuItem.menu.itemArray)
		if (i.state != NSControlStateValueOff) return kTitleX + kStateW;
	return kTitleX;
}
- (CGFloat)fittingWidth {
	CGFloat x = self.titleX + (self.icon ? 22 : 0);
	return x + ceil([self.label sizeWithAttributes:@{NSFontAttributeName: menuFont()}].width) + 24 + self.detailWidth + 10 + kInset;
}

- (void)drawRect:(NSRect)dirty {
	NSMenuItem *item = self.enclosingMenuItem;
	NSRect b = self.bounds;
	if (self.header) { // small grey title at the bottom of its row, on the title column like everything else
		NSDictionary *ha = @{NSFontAttributeName: [NSFont systemFontOfSize:11 weight:NSFontWeightSemibold], NSForegroundColorAttributeName: NSColor.secondaryLabelColor};
		[self.label drawAtPoint:NSMakePoint(self.titleX, kHeaderH - 17) withAttributes:ha];
		return;
	}
	BOOL hi = item.isHighlighted && item.isEnabled;
	if (hi) {
		[NSColor.selectedContentBackgroundColor setFill];
		[[NSBezierPath bezierPathWithRoundedRect:NSInsetRect(b, kInset, 0) xRadius:5 yRadius:5] fill];
	}
	NSColor *fg = !item.isEnabled ? NSColor.disabledControlTextColor : hi ? NSColor.selectedMenuItemTextColor : NSColor.labelColor;
	NSColor *dim = hi ? NSColor.selectedMenuItemTextColor : NSColor.secondaryLabelColor;
	CGFloat x = self.titleX;
	if (self.icon) {
		[self.icon drawInRect:NSMakeRect(x, (kItemH - 16) / 2, 16, 16) fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1 respectFlipped:YES hints:nil];
		x += 22;
	}
	NSDictionary *ta = @{NSFontAttributeName: menuFont(), NSForegroundColorAttributeName: fg};
	NSSize ts = [self.label sizeWithAttributes:ta];
	[self.label drawAtPoint:NSMakePoint(x, (kItemH - ts.height) / 2) withAttributes:ta];

	CGFloat right = NSMaxX(b) - kInset - 10; // every row's detail ends where the native shortcuts do; submenus show no arrow
	if (self.detail.length) {
		NSString *text = self.dot ? self.dotText : self.detail;
		NSDictionary *da = @{NSFontAttributeName: monoFont(), NSForegroundColorAttributeName: dim};
		NSSize ds = [text sizeWithAttributes:da];
		[text drawAtPoint:NSMakePoint(right - ds.width, (kItemH - ds.height) / 2) withAttributes:da];
		if (self.dot) { // the state as a coloured dot before the text
			[(hi ? NSColor.selectedMenuItemTextColor : self.dotColor) setFill];
			[[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(right - ds.width - kDotW, (kItemH - 7) / 2, 7, 7)] fill];
		}
	}
}

// a click on a drawn item does what a native one would: close the menu and send its action
- (void)mouseUp:(NSEvent *)e {
	NSMenuItem *item = self.enclosingMenuItem;
	if (item.hasSubmenu || !item.isEnabled) return;
	NSMenu *m = item.menu;
	[m cancelTracking];
	[m performActionForItemAtIndex:[m indexOfItem:item]];
}
@end

extern void trayOpened(void);
extern void trayClosed(void);

// observeTrayOpen calls trayOpened each time menu opens, and trayClosed as it closes.
static void observeTrayOpen(void *menu) {
	[NSNotificationCenter.defaultCenter addObserverForName:NSMenuDidBeginTrackingNotification object:(NSMenu *)menu
		queue:nil usingBlock:^(NSNotification *n) { trayOpened(); }];
	[NSNotificationCenter.defaultCenter addObserverForName:NSMenuDidEndTrackingNotification object:(NSMenu *)menu
		queue:nil usingBlock:^(NSNotification *n) { trayClosed(); }];
}

// setSectionHeader draws a disabled item as a section title. Runs on the main thread.
static void setSectionHeader(void *p) {
	NSMenuItem *item = p;
	DetailItemView *v = [[[DetailItemView alloc] initWithFrame:NSMakeRect(0, 0, 100, kHeaderH)] autorelease];
	v.autoresizingMask = NSViewWidthSizable;
	v.header = YES;
	v.label = item.title;
	item.view = v;
}

// setMenuDecor draws an item with a right-side detail (grey text, or a "\x02color|text" dot)
// and the Finder icon of path, through DetailItemView; with neither it stays a native item.
// Runs on the main thread.
static void setMenuDecor(void *p, const char *label, const char *detail, const char *path) {
	static NSMutableDictionary *icons;
	NSMenuItem *item = p;
	NSString *d = detail && *detail ? @(detail) : nil;
	NSImage *img = nil;
	if (path && *path) {
		if (!icons) icons = [NSMutableDictionary new];
		NSString *key = @(path);
		img = icons[key];
		if (!img && [key isEqualToString:@"tunnel"]) { // a reverse tunnel's: the window's tile, white servers on blue
			NSImage *glyph = [[NSImage imageWithSystemSymbolName:@"server.rack" accessibilityDescription:nil]
				imageWithSymbolConfiguration:[[NSImageSymbolConfiguration configurationWithPointSize:8 weight:NSFontWeightSemibold]
					configurationByApplyingConfiguration:[NSImageSymbolConfiguration configurationWithHierarchicalColor:NSColor.whiteColor]]];
			img = [NSImage imageWithSize:NSMakeSize(16, 16) flipped:NO drawingHandler:^BOOL(NSRect r) {
				[NSColor.systemBlueColor setFill];
				[[NSBezierPath bezierPathWithRoundedRect:NSInsetRect(r, 1, 1) xRadius:3.5 yRadius:3.5] fill];
				NSSize g = glyph.size;
				[glyph drawInRect:NSMakeRect((16 - g.width) / 2, (16 - g.height) / 2, g.width, g.height)];
				return YES;
			}];
			icons[key] = img;
		}
		if (!img) {
			img = [[[NSWorkspace sharedWorkspace] iconForFile:key] copy];
			img.size = NSMakeSize(16, 16);
			icons[key] = img;
			[img release];
		}
	}
	if (!d && !img) {
		if (item.view) item.view = nil;
		return;
	}
	DetailItemView *v = [item.view isKindOfClass:DetailItemView.class] ? (DetailItemView *)item.view : nil;
	if (!v) {
		v = [[[DetailItemView alloc] initWithFrame:NSMakeRect(0, 0, 100, kItemH)] autorelease];
		v.autoresizingMask = NSViewWidthSizable;
		item.view = v;
	}
	NSString *l = @(label);
	if (![v.label isEqualToString:l] || ![v.detail ?: @"" isEqualToString:d ?: @""] || v.icon != img) {
		v.label = l; v.detail = d; v.icon = img;
		CGFloat minW = item.menu.supermenu ? 0 : kMinW; // submenus stay as narrow as their rows
		[v setFrameSize:NSMakeSize(MAX(MAX(v.frame.size.width, v.fittingWidth), minW), kItemH)];
		v.needsDisplay = YES;
	}
}
*/
import "C"

import (
	"reflect"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// statusItem digs Wails' NSStatusItem out of the tray, which it doesn't expose; nil if a Wails
// upgrade moved it, or before the app has started.
func statusItem(tray *application.SystemTray) unsafe.Pointer { return native(tray, "nsStatusItem") }

// native reads field of the platform impl behind a Wails tray or menu item.
func native(v any, field string) unsafe.Pointer {
	impl := reflect.ValueOf(v).Elem().FieldByName("impl")
	if !impl.IsValid() || impl.IsNil() || impl.Elem().Kind() != reflect.Pointer {
		return nil
	}
	f := impl.Elem().Elem().FieldByName(field)
	if !f.IsValid() || f.Kind() != reflect.UnsafePointer {
		return nil
	}
	return unsafe.Pointer(f.Pointer())
}

// sectionHeaders turns the items into section titles. Before the app runs there are no native
// items (and no main thread to call): the next build, once the groups arrive, styles them.
func sectionHeaders(items []*application.MenuItem) {
	var ps []unsafe.Pointer
	for _, item := range items {
		if p := native(item, "nsMenuItem"); p != nil {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		return
	}
	application.InvokeSync(func() {
		for _, p := range ps {
			C.setSectionHeader(p)
		}
	})
}

// decorate draws the badges and icons Wails menus can't. On the main thread, which is also where
// Menu.Update swaps the NSMenuItems, so none is freed mid-call.
func decorate(details, icons map[*application.MenuItem]string) {
	application.InvokeSync(func() {
		for _, items := range []map[*application.MenuItem]string{details, icons} {
			for item := range items {
				p := native(item, "nsMenuItem")
				if p == nil {
					continue
				}
				strs := []*C.char{C.CString(item.Label()), C.CString(details[item]), C.CString(icons[item])}
				C.setMenuDecor(p, strs[0], strs[1], strs[2])
				for _, s := range strs {
					C.free(unsafe.Pointer(s))
				}
			}
		}
	})
}

// padRate left-pads a rate with figure spaces (digit-wide) to the length of "999 KB/s", which keeps
// the two lines right-aligned and the item's width steady.
func padRate(b int64) string {
	r := rate(b)
	return strings.Repeat("\u2007", max(0, 8-utf8.RuneCountInString(r))) + r
}

// showTray draws the menu bar item: the cat badged with the outbound mode, greyed while nothing is
// captured (no system proxy, no enhanced mode), plus upload over download unless the speed is hidden.
// Before the app has started there is no item to draw on: false, and the caller tries again with the
// next change (no one-line text label in the meantime, which the two lines would then replace).
func showTray(tray *application.SystemTray, icon []byte, t Traffic, mode, state string, showSpeed bool) bool {
	item := statusItem(tray)
	if item == nil {
		return false
	}
	badge, up, down := (*C.char)(nil), (*C.char)(nil), (*C.char)(nil)
	if letter := modeBadges[mode]; letter != "" {
		badge = C.CString(letter)
	}
	if showSpeed {
		up, down = C.CString(padRate(t.Up)), C.CString(padRate(t.Down))
	}
	// the icon is copied on the first call only, before setTray returns
	C.setTray(item, unsafe.Pointer(&icon[0]), C.int(len(icon)), badge, C.bool(state == ""), up, down)
	for _, p := range []unsafe.Pointer{unsafe.Pointer(badge), unsafe.Pointer(up), unsafe.Pointer(down)} {
		C.free(p) // free(NULL) is a no-op
	}
	return true
}

// onMenuThread runs fn on the main thread, where Wails' item setters then act at once. Called from
// elsewhere they wait on the main queue, which an open menu holds until it closes (setTray).
func onMenuThread(fn func()) { application.InvokeSync(fn) }

// trayOpen and trayClose are called as the menu bar menu opens and closes (onTrayOpen).
var trayOpen, trayClose func()

// onTrayOpen has open and closed called each time the menu opens and closes; false while the native
// menu doesn't exist yet. Wails rebuilds the menu inside the same NSMenu, so one observer lasts.
func onTrayOpen(menu *application.Menu, open, closed func()) bool {
	p := native(menu, "nsMenu")
	if p == nil {
		return false
	}
	trayOpen, trayClose = open, closed
	C.observeTrayOpen(p)
	return true
}

// trayTracksOpen: the menu says when it opens and closes, so what only it shows waits for it.
const trayTracksOpen = true

// traySpeed: the menu bar item shows the speed, unless hidden in the settings (showTray).
const traySpeed = true

// clearMenu empties the menu for a rebuild, releasing every item, submenus' too: Clear forgets the
// top level only, and the native items and their click closures of each rebuild would pile up.
func clearMenu(m *application.Menu) { m.Destroy() }

// menuRebuilt has nothing to do: the menu bar shows the menu itself, rebuilt in place.
func menuRebuilt(*application.SystemTray, *application.Menu) {}
