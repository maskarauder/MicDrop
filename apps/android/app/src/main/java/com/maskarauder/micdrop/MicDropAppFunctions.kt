package com.maskarauder.micdrop

import android.os.Build
import androidx.annotation.RequiresApi
import androidx.appfunctions.AppFunctionDeclaration
import androidx.appfunctions.AppFunctionSerializable
import androidx.appfunctions.AppFunctionService
import androidx.appfunctions.AppFunctionServiceEntryPoint

/**
 * Result returned after executing a MicDrop voice command.
 *
 * @property performed Whether the requested state was applied or already active.
 * @property message Human-readable confirmation or reason the action could not run.
 */
@AppFunctionSerializable(isDescribedByKDoc = true)
public class VoiceCommandResult(
    public val performed: Boolean,
    public val message: String
)

/**
 * Android 16+ AppFunctions entry point exposing MicDrop session and audio controls to
 * privileged system assistants such as Gemini.
 */
@RequiresApi(Build.VERSION_CODES.BAKLAVA)
@AppFunctionServiceEntryPoint(
    serviceName = "MicDropAppFunctionService",
    appFunctionXmlFileName = "micdrop_app_functions"
)
public abstract class BaseMicDropAppFunctionService : AppFunctionService() {
    /**
     * Connects MicDrop to the user's saved computer, or resumes a paused session.
     *
     * @return The resulting connection status and spoken confirmation.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    public fun connectMicDrop(): VoiceCommandResult = runCommand(VoiceCommandAction.CONNECT)

    /**
     * Stops the active or paused MicDrop audio session.
     *
     * @return The resulting stop status and spoken confirmation.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    public fun stopMicDrop(): VoiceCommandResult = runCommand(VoiceCommandAction.STOP)

    /**
     * Pauses an active listen-only MicDrop playback session.
     *
     * @return The resulting pause status and spoken confirmation.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    public fun pauseMicDrop(): VoiceCommandResult = runCommand(VoiceCommandAction.PAUSE)

    /**
     * Resumes a paused MicDrop session, or connects to the saved computer if idle.
     *
     * @return The resulting resume status and spoken confirmation.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    public fun resumeMicDrop(): VoiceCommandResult = runCommand(VoiceCommandAction.RESUME)

    /**
     * Mutes the phone microphone in MicDrop.
     *
     * @return The resulting mute status and spoken confirmation.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    public fun muteMicDrop(): VoiceCommandResult = runCommand(VoiceCommandAction.MUTE)

    /**
     * Unmutes the phone microphone in MicDrop.
     *
     * @return The resulting unmute status and spoken confirmation.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    public fun unmuteMicDrop(): VoiceCommandResult = runCommand(VoiceCommandAction.UNMUTE)

    /**
     * Deafens MicDrop by silencing desktop audio and muting the phone microphone.
     *
     * @return The resulting deafen status and spoken confirmation.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    public fun deafenMicDrop(): VoiceCommandResult = runCommand(VoiceCommandAction.DEAFEN)

    /**
     * Undeafens MicDrop by restoring desktop audio and unmuting the phone microphone.
     *
     * @return The resulting undeafen status and spoken confirmation.
     */
    @AppFunctionDeclaration(isDescribedByKDoc = true)
    public fun undeafenMicDrop(): VoiceCommandResult = runCommand(VoiceCommandAction.UNDEAFEN)

    private fun runCommand(action: VoiceCommandAction): VoiceCommandResult {
        val outcome = VoiceSessionBridge.executeFromAppFunction(applicationContext, action)
        return VoiceCommandResult(performed = outcome.performed, message = outcome.render(applicationContext))
    }
}
