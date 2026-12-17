//go:build windows

package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

// Toasts through the WinRT notification API, called directly instead of
// through Windows PowerShell. Runtime class names, IIDs and vtable slots are
// from the Windows SDK headers windows.data.xml.dom.h and
// windows.ui.notifications.h; WinRT interfaces derive from IInspectable, so
// their own methods start at slot 6.

const (
	classXMLDocument          = "Windows.Data.Xml.Dom.XmlDocument"
	classToastNotification    = "Windows.UI.Notifications.ToastNotification"
	classToastNotificationMgr = "Windows.UI.Notifications.ToastNotificationManager"

	slotXMLDocumentIOLoadXML                  = 6 // IXmlDocumentIO::LoadXml(HSTRING)
	slotToastFactoryCreateToastNotification   = 6 // IToastNotificationFactory::CreateToastNotification(IXmlDocument*, IToastNotification**)
	slotToastManagerCreateToastNotifierWithID = 7 // IToastNotificationManagerStatics::CreateToastNotifierWithId(HSTRING, IToastNotifier**)
	slotToastNotifierShow                     = 6 // IToastNotifier::Show(IToastNotification*)
)

var (
	iidIXMLDocument                     = mustGUID("f7f3a506-1e87-42d6-bcfb-b8c809fa5494")
	iidIXMLDocumentIO                   = mustGUID("6cd0e74e-ee65-4489-9ebf-ca43e87ba637")
	iidIToastNotificationFactory        = mustGUID("04124b20-82c6-4229-b109-fd9ed4662b53")
	iidIToastNotificationManagerStatics = mustGUID("50ac103f-d235-4598-bbef-98fe4d1a3ad4")
)

// showWinRTToast shows the toast XML under the app ID.
func showWinRTToast(appID, xml string) error {
	if err := findProcs(procRoInitialize, procRoUninitialize, procRoActivateInstance, procRoGetActivationFactory, procWindowsCreateString, procWindowsDeleteString); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	uninit, err := initWinRT()
	if err != nil {
		return err
	}
	defer uninit()

	doc, err := loadXMLDocument(xml)
	if err != nil {
		return err
	}
	defer doc.release()
	toast, err := newToastNotification(doc)
	if err != nil {
		return err
	}
	defer toast.release()
	notifier, err := newToastNotifier(appID)
	if err != nil {
		return err
	}
	defer notifier.release()

	hr, _, _ := syscall.SyscallN(notifier.vtbl[slotToastNotifierShow], uintptr(unsafe.Pointer(notifier)), uintptr(unsafe.Pointer(toast))) //nolint:gosec // COM call
	return hresultError("IToastNotifier.Show", hr)
}

// activateInstance creates a WinRT object with its default constructor and
// returns its IInspectable.
func activateInstance(class string) (*comObject, error) {
	name, err := newHString(class)
	if err != nil {
		return nil, err
	}
	defer name.free()
	var obj *comObject
	hr, _, _ := procRoActivateInstance.Call(uintptr(name), uintptr(unsafe.Pointer(&obj))) //nolint:gosec // out interface pointer
	if err := hresultError("RoActivateInstance "+class, hr); err != nil {
		return nil, err
	}
	return obj, nil
}

// activationFactory returns the activation factory or statics interface iid
// of a WinRT class.
func activationFactory(class string, iid *syscall.GUID) (*comObject, error) {
	name, err := newHString(class)
	if err != nil {
		return nil, err
	}
	defer name.free()
	var factory *comObject
	hr, _, _ := procRoGetActivationFactory.Call(uintptr(name), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&factory))) //nolint:gosec // IID and out interface pointer
	if err := hresultError("RoGetActivationFactory "+class, hr); err != nil {
		return nil, err
	}
	return factory, nil
}

// loadXMLDocument parses xml into a new XmlDocument and returns its
// IXmlDocument interface.
func loadXMLDocument(xml string) (*comObject, error) {
	inspectable, err := activateInstance(classXMLDocument)
	if err != nil {
		return nil, err
	}
	defer inspectable.release()
	docIO, err := inspectable.queryInterface(&iidIXMLDocumentIO)
	if err != nil {
		return nil, err
	}
	defer docIO.release()
	text, err := newHString(xml)
	if err != nil {
		return nil, err
	}
	defer text.free()
	hr, _, _ := syscall.SyscallN(docIO.vtbl[slotXMLDocumentIOLoadXML], uintptr(unsafe.Pointer(docIO)), uintptr(text)) //nolint:gosec // COM call
	if err := hresultError("IXmlDocumentIO.LoadXml", hr); err != nil {
		return nil, err
	}
	return inspectable.queryInterface(&iidIXMLDocument)
}

// newToastNotification creates a ToastNotification from an IXmlDocument.
func newToastNotification(doc *comObject) (*comObject, error) {
	factory, err := activationFactory(classToastNotification, &iidIToastNotificationFactory)
	if err != nil {
		return nil, err
	}
	defer factory.release()
	var toast *comObject
	hr, _, _ := syscall.SyscallN(factory.vtbl[slotToastFactoryCreateToastNotification], uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(doc)), uintptr(unsafe.Pointer(&toast))) //nolint:gosec // COM call
	if err := hresultError("IToastNotificationFactory.CreateToastNotification", hr); err != nil {
		return nil, err
	}
	return toast, nil
}

// newToastNotifier creates the toast notifier for an app ID. Unpackaged apps
// need the app ID registered under HKCU (registerAppID) for Windows to show
// its name.
func newToastNotifier(appID string) (*comObject, error) {
	manager, err := activationFactory(classToastNotificationMgr, &iidIToastNotificationManagerStatics)
	if err != nil {
		return nil, err
	}
	defer manager.release()
	id, err := newHString(appID)
	if err != nil {
		return nil, err
	}
	defer id.free()
	var notifier *comObject
	hr, _, _ := syscall.SyscallN(manager.vtbl[slotToastManagerCreateToastNotifierWithID], uintptr(unsafe.Pointer(manager)), uintptr(id), uintptr(unsafe.Pointer(&notifier))) //nolint:gosec // COM call
	if err := hresultError("IToastNotificationManagerStatics.CreateToastNotifierWithId", hr); err != nil {
		return nil, err
	}
	return notifier, nil
}
