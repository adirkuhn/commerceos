# kotlinx.serialization keeps its generated serializers.
-keepattributes *Annotation*, InnerClasses
-keepclassmembers class com.commerceos.mobile.** { *** Companion; }
-keepclasseswithmembers class com.commerceos.mobile.** { kotlinx.serialization.KSerializer serializer(...); }
# Ktor's optional pieces that are not on Android.
-dontwarn org.slf4j.**
-dontwarn java.lang.management.**
-dontwarn io.ktor.util.debug.**
# ML Kit (the QR reader) finds its parts through manifest entries and creates
# each ComponentRegistrar by reflection with its no-argument constructor.
# Its own rule keeps only the classes, and R8's full mode then drops those
# constructors: ML Kit registers nothing and BarcodeScanning.getClient()
# fails on a null (the v1.0.68 release crash on Scan QR code).
-keep class * implements com.google.firebase.components.ComponentRegistrar { <init>(); }
