//go:build darwin && cgo

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
extern int pulseCommand(void);

@interface PulseDelegate : NSObject <NSApplicationDelegate, WKNavigationDelegate, WKUIDelegate, NSWindowDelegate>
@property(nonatomic,strong) NSWindow *panel;
@property(nonatomic,strong) NSWindow *widget;
@property(nonatomic,copy) NSString *miniURL;
@property(nonatomic,copy) NSString *origin;
@end

@implementation PulseDelegate
- (NSWindow *)window:(NSString *)url mini:(BOOL)mini {
    NSUInteger style=NSWindowStyleMaskTitled|NSWindowStyleMaskClosable|NSWindowStyleMaskResizable|NSWindowStyleMaskMiniaturizable;
    NSRect frame=NSMakeRect(0,0,mini?270:1120,mini?168:780);
    NSWindow *w=[[NSWindow alloc] initWithContentRect:frame styleMask:style backing:NSBackingStoreBuffered defer:NO];
    w.title=mini?@"Pulse · Виджет":@"Pulse";
    w.releasedWhenClosed=NO;
    w.delegate=self;
    w.minSize=mini?NSMakeSize(155,76):NSMakeSize(640,475);
    w.appearance=[NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    if(mini)w.level=NSFloatingWindowLevel;
    [w center];
    [w setFrameAutosaveName:mini?@"PulseMini":@"PulsePanel"];
    WKWebViewConfiguration *config=[WKWebViewConfiguration new];
    config.websiteDataStore=WKWebsiteDataStore.nonPersistentDataStore;
    WKWebView *view=[[WKWebView alloc] initWithFrame:frame configuration:config];
    view.navigationDelegate=self;
    view.UIDelegate=self;
    w.contentView=view;
    [view loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:url]]];
    return w;
}
- (void)webView:(WKWebView *)v decidePolicyForNavigationAction:(WKNavigationAction *)a decisionHandler:(void (^)(WKNavigationActionPolicy))handler {
    BOOL allowed=a.targetFrame.mainFrame && [a.request.URL.absoluteString hasPrefix:self.origin];
    handler(allowed?WKNavigationActionPolicyAllow:WKNavigationActionPolicyCancel);
}
- (void)webView:(WKWebView *)v runJavaScriptConfirmPanelWithMessage:(NSString *)message initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(BOOL))complete {
    NSAlert *alert=[NSAlert new];
    alert.messageText=message;
    [alert addButtonWithTitle:@"Отмена"];
    [alert addButtonWithTitle:@"Подтвердить"];
    complete([alert runModal]==NSAlertSecondButtonReturn);
}
- (void)show:(NSWindow *)w {
    [NSApp activateIgnoringOtherApps:YES];
    [w makeKeyAndOrderFront:nil];
}
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)visible {
    [self show:self.panel]; return NO;
}
- (BOOL)windowShouldClose:(NSWindow *)window {
    [window orderOut:nil];return NO;
}
- (void)stopLoop {
    // stop: does not wake nextEventMatchingMask when called from a timer.
    [NSApp stop:nil];
    NSEvent *event=[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0];
    [NSApp postEvent:event atStart:YES];
}
- (void)tick:(NSTimer *)timer {
    switch(pulseCommand()){
        case -1:[self stopLoop];break;
        case 1:[self show:self.panel];break;
        case 2:
            if(!self.widget) self.widget=[self window:self.miniURL mini:YES];
            [self show:self.widget];break;
    }
}
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    [self stopLoop];return NSTerminateCancel;
}
@end

int pulseRun(const char *url, const char *mini){
    @autoreleasepool {
        NSApplication *app=[NSApplication sharedApplication];
        [app setActivationPolicy:NSApplicationActivationPolicyRegular];
        PulseDelegate *delegate=[PulseDelegate new];
        app.delegate=delegate;
        NSString *main=[NSString stringWithUTF8String:url];
        delegate.origin=[main componentsSeparatedByString:@"#"].firstObject;
        delegate.miniURL=[NSString stringWithUTF8String:mini];
        NSMenu *bar=[NSMenu new];
        NSMenuItem *item=[bar addItemWithTitle:@"Pulse" action:nil keyEquivalent:@""];
        NSMenu *menu=[NSMenu new];
        [menu addItemWithTitle:@"Скрыть Pulse" action:@selector(hide:) keyEquivalent:@"h"];
        [menu addItemWithTitle:@"Завершить Pulse" action:@selector(terminate:) keyEquivalent:@"q"];
        item.submenu=menu;
        NSMenuItem *edit=[bar addItemWithTitle:@"Правка" action:nil keyEquivalent:@""];
        NSMenu *actions=[[NSMenu alloc] initWithTitle:@"Правка"];
        [actions addItemWithTitle:@"Вырезать" action:@selector(cut:) keyEquivalent:@"x"];
        [actions addItemWithTitle:@"Копировать" action:@selector(copy:) keyEquivalent:@"c"];
        [actions addItemWithTitle:@"Вставить" action:@selector(paste:) keyEquivalent:@"v"];
        [actions addItemWithTitle:@"Выбрать всё" action:@selector(selectAll:) keyEquivalent:@"a"];
        edit.submenu=actions;
        app.mainMenu=bar;
        delegate.panel=[delegate window:main mini:NO];
        [app finishLaunching];
        [delegate show:delegate.panel];
        NSTimer *timer=[NSTimer scheduledTimerWithTimeInterval:0.25 target:delegate selector:@selector(tick:) userInfo:nil repeats:YES];
        [app run];
        [timer invalidate];
        app.delegate=nil;
    }
    return 0;
}
