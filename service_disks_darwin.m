#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

static char *xfile_disk_json(id value) {
 NSData *data = [NSJSONSerialization dataWithJSONObject:value options:0 error:nil];
 if (!data) return NULL;
 NSString *json = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
 char *result = strdup(json.UTF8String);
 [json release];
 return result;
}

char *xfile_disk_images(const char *plist, long length) {
 @autoreleasepool {
  NSData *data = [NSData dataWithBytes:plist length:(NSUInteger)length];
  id root = [NSPropertyListSerialization propertyListWithData:data options:NSPropertyListImmutable format:nil error:nil];
  if (![root isKindOfClass:[NSDictionary class]] || ![root[@"images"] isKindOfClass:[NSArray class]]) return NULL;
  NSMutableArray *images = [NSMutableArray array];
  NSCharacterSet *digits = [NSCharacterSet decimalDigitCharacterSet];
  for (id image in root[@"images"]) {
   if (![image isKindOfClass:[NSDictionary class]] || ![image[@"system-entities"] isKindOfClass:[NSArray class]]) continue;
   NSString *device = nil;
   NSMutableArray *paths = [NSMutableArray array];
   for (id entity in image[@"system-entities"]) {
    if (![entity isKindOfClass:[NSDictionary class]]) continue;
    id entry = entity[@"dev-entry"], path = entity[@"mount-point"];
    if ([entry isKindOfClass:[NSString class]] && [entry hasPrefix:@"/dev/disk"] && [entry length] > 9 &&
        [[entry substringFromIndex:9] rangeOfCharacterFromSet:digits.invertedSet].location == NSNotFound && !device) device = entry;
    if ([path isKindOfClass:[NSString class]] && [path hasPrefix:@"/"] && ![paths containsObject:path]) [paths addObject:path];
   }
   if (device && paths.count) [images addObject:@{ @"device":device, @"paths":paths }];
  }
  return xfile_disk_json(images);
 }
}

char *xfile_volume_locations(void) {
 @autoreleasepool {
  NSArray *keys = @[NSURLVolumeNameKey, NSURLVolumeUUIDStringKey, NSURLVolumeIsLocalKey,
                    NSURLVolumeIsBrowsableKey, NSURLIsHiddenKey];
  NSArray *urls = [[NSFileManager defaultManager] mountedVolumeURLsIncludingResourceValuesForKeys:keys
                                                 options:NSVolumeEnumerationSkipHiddenVolumes];
  if (!urls) return NULL;
  NSMutableArray *volumes = [NSMutableArray array];
  for (NSURL *url in urls) {
   NSDictionary *values = [url resourceValuesForKeys:keys error:nil];
   if (!values || !url.path) continue;
   [volumes addObject:@{ @"path":url.path,
                         @"name":values[NSURLVolumeNameKey] ?: @"",
                         @"id":values[NSURLVolumeUUIDStringKey] ?: @"",
                         @"local":@([values[NSURLVolumeIsLocalKey] boolValue]),
                         @"browsable":@([values[NSURLVolumeIsBrowsableKey] boolValue]),
                         @"hidden":@([values[NSURLIsHiddenKey] boolValue]) }];
  }
  return xfile_disk_json(volumes);
 }
}

char *xfile_volume_details(const char *path) {
 @autoreleasepool {
  NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path] isDirectory:YES];
  NSArray *keys = @[NSURLVolumeNameKey, NSURLVolumeURLKey, NSURLVolumeIsLocalKey,
                    NSURLVolumeIsBrowsableKey, NSURLIsHiddenKey];
  NSDictionary *values = [url resourceValuesForKeys:keys error:nil];
  NSURL *volume = values[NSURLVolumeURLKey];
  // Recheck the mount after enumeration: an unplugged drive must not report its parent disk's space.
  if (!values || ![volume.path isEqualToString:url.path] ||
      ![values[NSURLVolumeIsLocalKey] boolValue] || ![values[NSURLVolumeIsBrowsableKey] boolValue] ||
      [values[NSURLIsHiddenKey] boolValue]) return NULL;
  NSNumber *total = nil, *available = nil;
  BOOL totalOK = [url getResourceValue:&total forKey:NSURLVolumeTotalCapacityKey error:nil];
  BOOL availableOK = [url getResourceValue:&available forKey:NSURLVolumeAvailableCapacityKey error:nil];
  BOOL known = totalOK && availableOK && total && available && total.longLongValue > 0 &&
               available.longLongValue >= 0 && available.unsignedLongLongValue <= total.unsignedLongLongValue;
  return xfile_disk_json(@{ @"path":url.path, @"name":values[NSURLVolumeNameKey] ?: @"",
                            @"capacityKnown":@(known), @"totalBytes":known ? total : @0,
                            @"freeBytes":known ? available : @0 });
 }
}
