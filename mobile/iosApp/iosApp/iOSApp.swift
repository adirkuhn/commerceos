import SwiftUI
import Shared

@main
struct iOSApp: App {
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            ComposeView()
                .ignoresSafeArea()
                // commerceos://connect?server=... from the admin's QR code scanned with the
                // Camera app. The browser login comes back through ASWebAuthenticationSession.
                .onOpenURL { url in IosApp.shared.open(url: url.absoluteString) }
        }
        .onChange(of: scenePhase) { phase in
            if phase == .active { IosApp.shared.resume() }
        }
    }
}

/** The Compose Multiplatform UI from the Shared framework. */
struct ComposeView: UIViewControllerRepresentable {
    func makeUIViewController(context: Context) -> UIViewController {
        MainViewControllerKt.MainViewController()
    }

    func updateUIViewController(_ uiViewController: UIViewController, context: Context) {}
}
