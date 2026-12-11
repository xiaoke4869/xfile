#import <Foundation/Foundation.h>
#import <IOKit/IOKitLib.h>
#import <IOKit/IOBSD.h>
#include <stdlib.h>
#include <string.h>
static char *health_json(id object) {
 NSData *data=[NSJSONSerialization dataWithJSONObject:object options:0 error:nil];
 if(!data)return NULL;
 NSString *s=[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
 char *result=strdup(s.UTF8String);[s release];return result;
}
char *xfile_health_plist(const char *data,long length) {
 @autoreleasepool {
 id p=[NSPropertyListSerialization propertyListWithData:[NSData dataWithBytes:data length:length] options:NSPropertyListImmutable format:nil error:nil];
 if(![p isKindOfClass:[NSDictionary class]])return NULL;
 // diskutil plists may include dates or binary values; serialize only JSON-compatible values.
 NSData *json=[NSJSONSerialization isValidJSONObject:p]?[NSJSONSerialization dataWithJSONObject:p options:0 error:nil]:nil;
 if(!json)return NULL;
 return health_json(p);
 }
}
char *xfile_health_hardware(const char *bsd) {
 @autoreleasepool {
 io_service_t service=IOServiceGetMatchingService(kIOMainPortDefault,IOBSDNameMatching(kIOMainPortDefault,0,bsd));
 if(!service)return NULL;
 NSMutableDictionary *result=[NSMutableDictionary dictionary];
 NSArray *keys=@[@"Serial Number",@"Firmware Revision"];
 NSArray *names=@[@"serial",@"firmware"];
 for(NSUInteger i=0;i<keys.count;i++){
  CFTypeRef v=IORegistryEntrySearchCFProperty(service,kIOServicePlane,(CFStringRef)keys[i],kCFAllocatorDefault,kIORegistryIterateRecursively|kIORegistryIterateParents);
  if(v){if(CFGetTypeID(v)==CFStringGetTypeID())result[names[i]]=[(NSString *)v stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];CFRelease(v);}
 }
 IOObjectRelease(service);return health_json(result);
 }
}
