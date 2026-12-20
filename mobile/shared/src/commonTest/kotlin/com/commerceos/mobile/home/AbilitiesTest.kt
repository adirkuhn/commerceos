package com.commerceos.mobile.home

import com.commerceos.mobile.api.ModuleState
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class AbilitiesTest {
    private val allOn = listOf("catalog", "sales", "warehouse", "marketing", "financial").map { ModuleState(it, true) }

    @Test
    fun ownersAndStaffRolesMayDoEverything() {
        val a = abilitiesOf("customer_owner", null, allOn)
        assertEquals(Abilities(true, true, true, true, true, true, true, true, addGeneral = true, remove = true), a)
    }

    @Test
    fun aReadOnlyUserMayOnlyWhatItsGroupsHold() {
        val none = abilitiesOf(READ_ONLY_ROLE, emptyList(), allOn)
        assertFalse(none.changePrice)
        assertFalse(none.recount)
        assertFalse(none.promote)
        assertFalse(none.acknowledgeExpiry)
        assertFalse(none.upload)
        assertFalse(none.addGeneral)
        assertFalse(none.remove)
        assertTrue(none.receive, "receiving goods is open to every role (staff)")
        assertTrue(none.orders)
        assertTrue(none.products)

        val some = abilitiesOf(READ_ONLY_ROLE, listOf(Rules.CHANGE_PRICE, Rules.ACKNOWLEDGE_EXPIRY), allOn)
        assertTrue(some.changePrice)
        assertTrue(some.acknowledgeExpiry)
        assertFalse(some.recount)
        assertFalse(some.promote)

        val stock = abilitiesOf(READ_ONLY_ROLE, listOf(Rules.ADD_MOVEMENT, Rules.MARK_DAMAGED_LOST), allOn)
        assertTrue(stock.addGeneral)
        assertTrue(stock.remove)
        assertFalse(stock.recount)

        val unread = abilitiesOf(READ_ONLY_ROLE, null, allOn)
        assertFalse(unread.changePrice, "rules not read: hidden")
    }

    @Test
    fun aModuleThatIsOffHidesItsActions() {
        val noMarketing = abilitiesOf("customer_admin", null, allOn.map { if (it.id == "marketing") it.copy(enabled = false) else it })
        assertFalse(noMarketing.promote)
        assertTrue(noMarketing.changePrice)

        val noWarehouse = abilitiesOf("customer_admin", null, allOn.map { if (it.id == "warehouse") it.copy(enabled = false) else it })
        assertFalse(noWarehouse.orders)
        assertFalse(noWarehouse.recount)
        assertFalse(noWarehouse.receive)
        assertFalse(noWarehouse.addGeneral)
        assertFalse(noWarehouse.remove)
        assertTrue(noWarehouse.products)

        val unknown = abilitiesOf("customer_admin", null, null)
        assertTrue(unknown.products && unknown.orders && unknown.promote, "modules not read: those on by default count as on")
        assertFalse(unknown.upload, "financial is off by default")
    }

    @Test
    fun noRoleNoAbilities() {
        assertEquals(Abilities(), abilitiesOf(null, null, allOn))
    }

    @Test
    fun theTabsFollowTheAbilities() {
        assertEquals(listOf(AppTab.Home, AppTab.Orders, AppTab.Products, AppTab.Expiring), visibleTabs(abilitiesOf("customer_owner", null, allOn), showExpiring = true))
        assertEquals(listOf(AppTab.Home, AppTab.Orders, AppTab.Products), visibleTabs(abilitiesOf("customer_owner", null, allOn), showExpiring = false))
        assertEquals(listOf(AppTab.Home), visibleTabs(Abilities(), showExpiring = false))
    }
}
