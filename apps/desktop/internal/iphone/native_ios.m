#import <UIKit/UIKit.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>
#include "_cgo_export.h"

void halyardNoBackup(const char *path) {
    NSURL *dir = [NSURL fileURLWithPath:@(path) isDirectory:YES];
    NSError *err = nil;
    if (![dir setResourceValue:@YES forKey:NSURLIsExcludedFromBackupKey error:&err]) {
        NSLog(@"halyard: backups may include the state folder: %@", err);
    }
}

static void opened(NSSet<UIOpenURLContext *> *contexts) {
    for (UIOpenURLContext *c in contexts) {
        NSString *url = c.URL.absoluteString;
        // Go answers on its own time, never on the main thread.
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
            halyardOpened((char *)url.UTF8String);
        });
    }
}

// Wails' scene delegate (application_ios_delegate.m), which doesn't pass on
// the links that iOS hands it.
@interface WailsSceneDelegate : UIResponder <UIWindowSceneDelegate>
@end

@implementation WailsSceneDelegate (Halyard)

+ (void)load {
    // A link that starts the app comes with the scene. Exchanged, so
    // halyard_scene:… below is Wails' own method.
    Method theirs = class_getInstanceMethod(self, @selector(scene:willConnectToSession:options:));
    Method ours = class_getInstanceMethod(self, @selector(halyard_scene:willConnectToSession:options:));

    // Wails lets the web view go to any page, and every page in it can call
    // Go. Only the app's own stay; the rest open in the browser.
    Method go = class_getInstanceMethod(objc_getClass("WailsViewController"),
        @selector(webView:decidePolicyForNavigationAction:decisionHandler:));
    if (!theirs || !ours || !go) {
        // Wails changed: don't run without the check above.
        NSLog(@"halyard: Wails' iOS classes are not as expected");
        abort();
    }
    method_exchangeImplementations(theirs, ours);
    method_setImplementation(go, imp_implementationWithBlock(^(id me, WKWebView *view, WKNavigationAction *action, void (^decide)(WKNavigationActionPolicy)) {
        NSURL *url = action.request.URL;
        NSString *scheme = url.scheme.lowercaseString;
        if ([scheme isEqualToString:@"wails"] || [scheme isEqualToString:@"about"]) {
            decide(WKNavigationActionPolicyAllow);
            return;
        }
        decide(WKNavigationActionPolicyCancel);
        if ([@[@"https", @"http", @"mailto"] containsObject:scheme ?: @""]) {
            [UIApplication.sharedApplication openURL:url options:@{} completionHandler:nil];
        }
    }));
}

- (void)halyard_scene:(UIScene *)scene willConnectToSession:(UISceneSession *)session options:(UISceneConnectionOptions *)options {
    [self halyard_scene:scene willConnectToSession:session options:options];
    opened(options.URLContexts);
}

- (void)scene:(UIScene *)scene openURLContexts:(NSSet<UIOpenURLContext *> *)contexts {
    opened(contexts);
}

@end
