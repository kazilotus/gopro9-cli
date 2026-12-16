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
    [super keyDown:event];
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
        gWindow.contentAspectRatio = NSMakeSize(16, 9);
        gWindow.collectionBehavior = NSWindowCollectionBehaviorFullScreenPrimary;

        GVView *view = [[GVView alloc] initWithFrame:rect];
        view.wantsLayer = YES;
        view.layer.backgroundColor = CGColorGetConstantColor(kCGColorBlack);

        gLayer = [AVSampleBufferDisplayLayer layer];
        gLayer.videoGravity = AVLayerVideoGravityResizeAspect;
        gLayer.frame = view.layer.bounds;
        gLayer.autoresizingMask = kCALayerWidthSizable | kCALayerHeightSizable;
        gLayer.contentsScale = gWindow.backingScaleFactor;
        gLayer.preventsDisplaySleepDuringVideoPlayback = YES;
        if (rotate == 180) {
            gLayer.transform = CATransform3DMakeRotation(M_PI, 0, 0, 1);
        }
        [view.layer addSublayer:gLayer];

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
        if (!gSized && dims.width > 0 && dims.height > 0 && !gClosed) {
            gSized = YES;
            gWindow.contentAspectRatio = NSMakeSize(dims.width, dims.height);
            NSRect content = [gWindow contentRectForFrameRect:gWindow.frame];
            CGFloat w = content.size.width;
            [gWindow setContentSize:NSMakeSize(w, w * dims.height / dims.width)];
            [gWindow center];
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

void gv_close(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!gClosed) {
            [gWindow performClose:nil];
        }
    });
}
