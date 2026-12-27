// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class VoiceCommandHandoffTest {
    private var now = 10L
    private val handoff = VoiceCommandHandoff { now }
    private val connect = VoiceCommandAction.CONNECT
    private val resume = VoiceCommandAction.RESUME

    @Test fun stopBeforeDeliveryCannotReopenTheSession() {
        for (action in listOf(connect, resume)) {
            val id = handoff.begin(action)
            assertTrue(handoff.stop())
            assertNull(handoff.takeDeadline(id, action))
            assertFalse(handoff.stop())
        }
    }

    @Test fun delayedDeliveryConsumesOnlyTheRemainingTimeOnce() {
        val id = handoff.begin(connect)
        now += 4_999
        assertEquals(5_010L, handoff.takeDeadline(id, connect))
        assertNull(handoff.takeDeadline(id, connect))
        val expired = handoff.begin(resume)
        now += 5_000
        assertNull(handoff.takeDeadline(expired, resume))
    }

    @Test fun onlyTheCurrentLaunchAndActionMatchInTheIssuingProcess() {
        val stale = handoff.begin(connect)
        val current = handoff.begin(resume)
        handoff.abandon(stale)
        assertNull(handoff.takeDeadline(stale, connect))
        assertNull(handoff.takeDeadline(current, connect))
        assertNull(handoff.takeDeadline(null, resume))
        assertNull(VoiceCommandHandoff { now }.takeDeadline(current, resume))
        assertNotNull(handoff.takeDeadline(current, resume))
        val failed = handoff.begin(connect)
        handoff.abandon(failed)
        assertNull(handoff.takeDeadline(failed, connect))
    }

    @Test fun stopCancelsDeliveredCommandAndPermissionEvenWithAnOutstandingLaunch() {
        val id = handoff.begin(connect)
        var queued = handoff.takeDeadline(id, connect)
        var permission = true
        val cancelQueue = {
            val hadWork = queued != null
            queued = null
            hadWork
        }
        val cancelPermission = {
            val hadWork = permission
            permission = false
            hadWork
        }
        handoff.register(cancelQueue)
        handoff.register(cancelPermission)
        val later = handoff.begin(resume)
        assertTrue(handoff.stop())
        assertNull(queued)
        assertFalse(permission)
        assertNull(handoff.takeDeadline(later, resume))
        assertFalse(handoff.stop())
        handoff.unregister(cancelPermission)
        permission = true
        assertFalse(handoff.stop())
        assertTrue(permission)
    }

    @Test fun stopDuringPermissionCountsAsWorkWithoutAnActiveService() {
        val cancel = { true }
        handoff.register(cancel)
        val state = VoiceCommandState(busyConnecting = handoff.stop())
        val plan = VoiceCommandPlanner.plan(VoiceCommandAction.STOP, state)
        assertEquals(VoiceCommandEffect.Stop, plan.effect)
        handoff.unregister(cancel)
        assertFalse(handoff.stop())
    }
}
