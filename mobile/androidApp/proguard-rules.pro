# kotlinx.serialization keeps its generated serializers.
-keepattributes *Annotation*, InnerClasses
-keepclassmembers class com.commerceos.mobile.** { *** Companion; }
-keepclasseswithmembers class com.commerceos.mobile.** { kotlinx.serialization.KSerializer serializer(...); }
# Ktor's optional pieces that are not on Android.
-dontwarn org.slf4j.**
-dontwarn java.lang.management.**
-dontwarn io.ktor.util.debug.**
