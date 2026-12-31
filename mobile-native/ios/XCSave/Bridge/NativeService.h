#import <Foundation/Foundation.h>
NS_ASSUME_NONNULL_BEGIN
typedef NSString * _Nonnull (^XCSaveNativeServiceCallback)(NSString * _Nonnull request);
FOUNDATION_EXPORT BOOL XCSaveRegisterNativeService(XCSaveNativeServiceCallback callback);
NS_ASSUME_NONNULL_END

