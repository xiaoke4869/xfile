#import <AppKit/AppKit.h>

static NSString *const XFileDiskAccessGuideSeen = @"XFileDiskAccessGuideSeen";

int xfile_disk_access_guide_seen(void) {
    @autoreleasepool {
        return [NSUserDefaults.standardUserDefaults boolForKey:XFileDiskAccessGuideSeen];
    }
}

void xfile_mark_disk_access_guide_seen(void) {
    @autoreleasepool {
        [NSUserDefaults.standardUserDefaults setBool:YES forKey:XFileDiskAccessGuideSeen];
    }
}

int xfile_open_disk_access_settings(void) {
    @autoreleasepool {
        // Apple documents these links in the macOS SDK's EndpointSecurity/ESClient.h.
        NSString *link;
        if (@available(macOS 13.0, *)) {
            link = @"x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_AllFiles";
        } else {
            link = @"x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles";
        }
        return [NSWorkspace.sharedWorkspace openURL:[NSURL URLWithString:link]];
    }
}
