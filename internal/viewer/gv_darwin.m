// gv_darwin.m — AVSampleBufferDisplayLayer viewer. Compressed H.264 in,
// pixels out, nothing buffered in between.
#import <Cocoa/Cocoa.h>
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <QuartzCore/QuartzCore.h>

#include "gv.h"

static NSWindow *gWindow;
static AVSampleBufferDisplayLayer *gLayer;
static CMVideoFormatDescriptionRef gFormat;
static BOOL gSized;
static BOOL gClosed;
static int gRotate;      // 0, 90, 180, 270 clockwise
static int gWidth, gHeight; // coded picture size, 0 until known

// gv_apply_rotation sizes and turns the display layer so the picture fills
// the view at the current rotation. Main thread only.
static void gv_apply_rotation(NSView *view) {
    CGRect b = view.bounds;
    BOOL quarter = (gRotate == 90 || gRotate == 270);
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    gLayer.position = CGPointMake(CGRectGetMidX(b), CGRectGetMidY(b));
    if (quarter) {
        gLayer.bounds = CGRectMake(0, 0, b.size.height, b.size.width);
    } else {
        gLayer.bounds = CGRectMake(0, 0, b.size.width, b.size.height);
    }
    // CALayer rotates counter-clockwise for positive angles; we want clockwise.
    gLayer.transform = CATransform3DMakeRotation(-gRotate * M_PI / 180.0, 0, 0, 1);
    [CATransaction commit];
}

// gv_fit_window gives the window the picture's aspect ratio at the current
// rotation, keeping its current width. Main thread only.
static void gv_fit_window(void) {
    if (gWidth <= 0 || gHeight <= 0 || gClosed) {
        return;
    }
    BOOL quarter = (gRotate == 90 || gRotate == 270);
    CGFloat pw = quarter ? gHeight : gWidth;
    CGFloat ph = quarter ? gWidth : gHeight;
    gWindow.contentAspectRatio = NSMakeSize(pw, ph);
    NSRect content = [gWindow contentRectForFrameRect:gWindow.frame];
    CGFloat w = content.size.width;
    CGFloat h = w * ph / pw;
    NSRect screen = gWindow.screen.visibleFrame;
    if (h > screen.size.height * 0.9) { // portrait windows get tall fast
        h = screen.size.height * 0.9;
        w = h * pw / ph;
    }
    [gWindow setContentSize:NSMakeSize(w, h)];
    [gWindow center];
}

static void gv_stop_runloop(void) {
    [NSApp stop:nil];
    // stop: takes effect only after the next event; post one so run returns now.
    NSEvent *wake = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
                                       location:NSZeroPoint
                                  modifierFlags:0
                                      timestamp:0
                                   windowNumber:0
                                        context:nil
                                        subtype:0
                                          data1:0
                                          data2:0];
    [NSApp postEvent:wake atStart:YES];
}

@interface GVView : NSView
@end

@implementation GVView
- (BOOL)acceptsFirstResponder { return YES; }
- (void)keyDown:(NSEvent *)event {
    if (event.keyCode == 53) { // Escape
        [self.window performClose:nil];
        return;
    }
    NSString *chars = event.charactersIgnoringModifiers;
    if ([chars isEqualToString:@"r"]) { // rotate clockwise
        gv_set_rotation((gRotate + 90) % 360);
        return;
    }
    if ([chars isEqualToString:@"R"]) { // rotate counter-clockwise
        gv_set_rotation((gRotate + 270) % 360);
        return;
    }
    [super keyDown:event];
}
- (void)layout {
    [super layout];
    gv_apply_rotation(self);
}
- (void)viewDidChangeBackingProperties {
    [super viewDidChangeBackingProperties];
    gLayer.contentsScale = self.window.backingScaleFactor;
}
@end

@interface GVDelegate : NSObject <NSWindowDelegate, NSApplicationDelegate>
@end

@implementation GVDelegate
- (void)windowWillClose:(NSNotification *)notification {
    gClosed = YES;
    gv_stop_runloop();
}
- (void)quit:(id)sender {
    [gWindow performClose:nil];
}
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender { return NO; }
@end

static GVDelegate *gDelegate;

int gv_init(const char *title, int rotate) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
        gDelegate = [GVDelegate new];
        NSApp.delegate = gDelegate;

        NSMenu *bar = [NSMenu new];
        NSMenuItem *appItem = [NSMenuItem new];
        [bar addItem:appItem];
        NSMenu *appMenu = [NSMenu new];
        NSMenuItem *quit = [[NSMenuItem alloc] initWithTitle:@"Close viewer" action:@selector(quit:) keyEquivalent:@"q"];
        quit.target = gDelegate;
        [appMenu addItem:quit];
        NSMenuItem *closeItem = [[NSMenuItem alloc] initWithTitle:@"Close window" action:@selector(quit:) keyEquivalent:@"w"];
        closeItem.target = gDelegate;
        [appMenu addItem:closeItem];
        appItem.submenu = appMenu;
        NSApp.mainMenu = bar;

        NSRect rect = NSMakeRect(0, 0, 960, 540);
        NSWindowStyleMask style = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable |
                                  NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable;
        gWindow = [[NSWindow alloc] initWithContentRect:rect styleMask:style backing:NSBackingStoreBuffered defer:NO];
        gWindow.title = [NSString stringWithUTF8String:title];
        gWindow.delegate = gDelegate;
        gWindow.releasedWhenClosed = NO;
        gWindow.contentAspectRatio = (rotate == 90 || rotate == 270) ? NSMakeSize(9, 16) : NSMakeSize(16, 9);
        gWindow.collectionBehavior = NSWindowCollectionBehaviorFullScreenPrimary;

        GVView *view = [[GVView alloc] initWithFrame:rect];
        view.wantsLayer = YES;
        view.layer.backgroundColor = CGColorGetConstantColor(kCGColorBlack);

        gLayer = [AVSampleBufferDisplayLayer layer];
        gLayer.videoGravity = AVLayerVideoGravityResizeAspect;
        gLayer.contentsScale = gWindow.backingScaleFactor;
        gLayer.preventsDisplaySleepDuringVideoPlayback = YES;
        [view.layer addSublayer:gLayer];
        gRotate = rotate;
        gv_apply_rotation(view);

        gWindow.contentView = view;
        [gWindow makeFirstResponder:view];
        [gWindow center];
        [gWindow makeKeyAndOrderFront:nil];
        [NSApp activateIgnoringOtherApps:YES];
        return 0;
    }
}

int gv_set_format(const uint8_t *sps, size_t sps_len, const uint8_t *pps, size_t pps_len, int *width, int *height) {
    const uint8_t *sets[2] = {sps, pps};
    size_t sizes[2] = {sps_len, pps_len};
    CMVideoFormatDescriptionRef fmt = NULL;
    OSStatus st = CMVideoFormatDescriptionCreateFromH264ParameterSets(kCFAllocatorDefault, 2, sets, sizes, 4, &fmt);
    if (st != noErr) {
        return (int)st;
    }
    CMVideoDimensions dims = CMVideoFormatDescriptionGetDimensions(fmt);
    *width = dims.width;
    *height = dims.height;
    CMVideoFormatDescriptionRef old = gFormat;
    gFormat = fmt;
    if (old) {
        CFRelease(old);
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        [gLayer flush];
        gWidth = dims.width;
        gHeight = dims.height;
        if (!gSized && dims.width > 0 && dims.height > 0) {
            gSized = YES;
            gv_fit_window();
        }
    });
    return 0;
}

int gv_enqueue(const uint8_t *data, size_t len) {
    if (gFormat == NULL || gClosed) {
        return -1;
    }
    CMBlockBufferRef block = NULL;
    OSStatus st = CMBlockBufferCreateWithMemoryBlock(kCFAllocatorDefault, NULL, len, kCFAllocatorDefault, NULL, 0, len, 0, &block);
    if (st != noErr) {
        return (int)st;
    }
    st = CMBlockBufferReplaceDataBytes(data, block, 0, len);
    if (st != noErr) {
        CFRelease(block);
        return (int)st;
    }
    CMSampleBufferRef sample = NULL;
    size_t sampleSize = len;
    st = CMSampleBufferCreateReady(kCFAllocatorDefault, block, gFormat, 1, 0, NULL, 1, &sampleSize, &sample);
    CFRelease(block);
    if (st != noErr) {
        return (int)st;
    }
    CFArrayRef attachments = CMSampleBufferGetSampleAttachmentsArray(sample, true);
    if (attachments != NULL && CFArrayGetCount(attachments) > 0) {
        CFMutableDictionaryRef dict = (CFMutableDictionaryRef)CFArrayGetValueAtIndex(attachments, 0);
        CFDictionarySetValue(dict, kCMSampleAttachmentKey_DisplayImmediately, kCFBooleanTrue);
    }
    int reset = 0;
    if (gLayer.status == AVQueuedSampleBufferRenderingStatusFailed) {
        [gLayer flush];
        reset = 1;
    }
    [gLayer enqueueSampleBuffer:sample];
    CFRelease(sample);
    return reset;
}

void gv_run(void) {
    @autoreleasepool {
        [NSApp run];
    }
}

void gv_set_rotation(int degrees) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gClosed) {
            return;
        }
        gRotate = ((degrees % 360) + 360) % 360;
        gv_apply_rotation(gWindow.contentView);
        gv_fit_window();
    });
}

int gv_rotation(void) { return gRotate; }

void gv_set_title(const char *title) {
    NSString *t = [NSString stringWithUTF8String:title];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!gClosed) {
            gWindow.title = t;
        }
    });
}

void gv_close(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!gClosed) {
            [gWindow performClose:nil];
        }
    });
}
