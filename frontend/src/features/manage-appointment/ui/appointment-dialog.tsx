import {Dialog, DialogContent} from "@/shared/ui/shadcn/dialog"
import {Popover, PopoverContent, PopoverPortal, PopoverPositioner} from "@/shared/ui/shadcn/popover"
import {AppointmentDialogFormContent} from "./appointment-dialog-form-content"
import {useAppointmentDialogForm} from "./use-appointment-dialog-form"
import type {AppointmentDialogProps} from "./appointment-dialog-types"

export type {PatientCourseOption, PatientCourseIdentity, CourseSessionInput} from "./appointment-dialog-types"

export const AppointmentDialog = (props: AppointmentDialogProps) => {
    const form = useAppointmentDialogForm(props)
    const content = <AppointmentDialogFormContent
        appointment={props.appointment}
        copyFrom={props.copyFrom}
        procedures={props.procedures}
        patientCourses={props.patientCourses}
        patientCoursesLoading={props.patientCoursesLoading}
        patientCoursesError={props.patientCoursesError}
        onRetryPatientCourses={props.onRetryPatientCourses}
        timeStepMinutes={props.timeStepMinutes}
        onDelete={props.onDelete}
        onDuplicate={props.onDuplicate}
        onFindMove={props.onFindMove}
        form={form}
    />

    if (props.anchor && !props.appointment) {
        return <Popover modal={false} onOpenChange={nextOpen => !nextOpen && form.handleClose()} open={props.open}>
            <PopoverPortal>
                <PopoverPositioner align="start" anchor={{getBoundingClientRect: () => props.anchor!}} collisionPadding={16} side="right" sideOffset={8}>
                    <PopoverContent aria-labelledby="appointment-dialog-title" className="text-left">{content}</PopoverContent>
                </PopoverPositioner>
            </PopoverPortal>
        </Popover>
    }

    return <Dialog onOpenChange={nextOpen => !nextOpen && form.handleClose()} open={props.open}>
        <DialogContent aria-labelledby="appointment-dialog-title" className="min-w-0 max-h-[calc(100dvh-2rem)] max-w-[calc(100%-1rem)] overflow-x-hidden overflow-y-auto p-4 text-left sm:max-w-[34rem] sm:p-6" showCloseButton={false}>
            {content}
        </DialogContent>
    </Dialog>
}
