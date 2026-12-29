#import <UIKit/UIKit.h>
#import <AuthenticationServices/AuthenticationServices.h>
#include <stdlib.h>
#include <string.h>

extern void openbarGoogleAuthDone(char *raw, char *err);

@interface OpenBarAuthPresenter : NSObject <ASWebAuthenticationPresentationContextProviding>
@end

@implementation OpenBarAuthPresenter
- (ASPresentationAnchor)presentationAnchorForWebAuthenticationSession:(ASWebAuthenticationSession *)session {
    UIWindow *fallback = nil;
    for (UIScene *scene in UIApplication.sharedApplication.connectedScenes) {
        if (![scene isKindOfClass:[UIWindowScene class]]) continue;
        UIWindowScene *ws = (UIWindowScene *)scene;
        for (UIWindow *w in ws.windows) {
            if (w.isKeyWindow) return w;
            if (!fallback) fallback = w;
        }
    }
    return fallback;
}
@end

static ASWebAuthenticationSession *gSession = nil;
static OpenBarAuthPresenter *gPresenter = nil;
static int gGeneration = 0;

static void openbar_finish(char *raw, char *err) {
    openbarGoogleAuthDone(raw, err);
    if (raw) free(raw);
    if (err) free(err);
}

static void openbar_web_auth_begin(NSString *urlString, NSString *scheme) {
    NSURL *url = [NSURL URLWithString:urlString];
    if (!url) {
        openbar_finish(NULL, strdup("google auth: invalid URL"));
        return;
    }
    if (!gPresenter) gPresenter = [[OpenBarAuthPresenter alloc] init];
    if (gSession) {
        ASWebAuthenticationSession *old = gSession;
        gSession = nil;
        [old cancel];
    }
    int gen = ++gGeneration;
    gSession = [[ASWebAuthenticationSession alloc] initWithURL:url callbackURLScheme:scheme completionHandler:^(NSURL *callbackURL, NSError *error) {
        if (gen != gGeneration) return;
        gSession = nil;
        if (callbackURL) {
            const char *raw = callbackURL.absoluteString.UTF8String;
            openbar_finish(raw ? strdup(raw) : NULL, NULL);
            return;
        }
        if (error && [error.domain isEqualToString:ASWebAuthenticationSessionErrorDomain] && error.code == ASWebAuthenticationSessionErrorCodeCanceledLogin) {
            openbar_finish(NULL, NULL);
            return;
        }
        const char *desc = error ? error.localizedDescription.UTF8String : NULL;
        openbar_finish(NULL, strdup(desc ? desc : "google auth failed"));
    }];
    gSession.presentationContextProvider = gPresenter;
    gSession.prefersEphemeralWebBrowserSession = NO;
    if (![gSession start]) {
        gSession = nil;
        openbar_finish(NULL, strdup("google auth: cannot start browser session"));
    }
}

void openbar_web_auth(const char *url, const char *scheme) {
    char *u = strdup(url ? url : "");
    char *s = strdup(scheme ? scheme : "");
    dispatch_async(dispatch_get_main_queue(), ^{
        NSString *us = [NSString stringWithUTF8String:u];
        NSString *ss = [NSString stringWithUTF8String:s];
        free(u);
        free(s);
        openbar_web_auth_begin(us, ss);
    });
}

void openbar_web_auth_cancel(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        gGeneration++;
        if (gSession) {
            ASWebAuthenticationSession *s = gSession;
            gSession = nil;
            [s cancel];
        }
    });
}
