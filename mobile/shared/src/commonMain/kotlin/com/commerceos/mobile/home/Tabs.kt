package com.commerceos.mobile.home

/** The tabs at the bottom of the app. */
enum class AppTab { Home, Orders, Products, Expiring }

/** The tabs to show: Home always; the others as the user's role and the shop's modules allow, Expiring when switched on and available. */
fun visibleTabs(abilities: Abilities, showExpiring: Boolean): List<AppTab> = buildList {
    add(AppTab.Home)
    if (abilities.orders) add(AppTab.Orders)
    if (abilities.products) add(AppTab.Products)
    if (showExpiring) add(AppTab.Expiring)
}
