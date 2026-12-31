#import "NativeService.h"
@import XCSaveEngine;

@interface XCSaveNativeServiceAdapter : NSObject <XCSaveEnginebridgeSaveService>
@property(nonatomic, copy) XCSaveNativeServiceCallback callback;
@end

@implementation XCSaveNativeServiceAdapter
- (NSString * _Nonnull)execute:(NSString * _Nullable)request {
    return self.callback(request ?: @"");
}
@end

BOOL XCSaveRegisterNativeService(XCSaveNativeServiceCallback callback) {
    static XCSaveNativeServiceAdapter *adapter;
    adapter = [XCSaveNativeServiceAdapter new];
    adapter.callback = callback;
    XCSaveEnginebridgeSetSaveService(adapter);
    return YES;
}

