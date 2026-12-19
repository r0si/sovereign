# Rootkit driver build rules (operator-run, WDK, Windows x64)
# Not invoked by the repository CI; the driver is compiled out-of-tree with a WDK
# matching the target Windows version. Output is never committed.
#
#   set WDK_ROOT=C:\Program Files (x86)\Windows Kits\10
#   nmake /f Makefile
#
# The driver is for isolated test VMs with test signing (bcdedit /set testsigning on).
# See README.md for the interface contract and honest limits.

ROOTKIT = rootkit
WDK_ROOT ?= C:\Program Files (x86)\Windows Kits\10
W10_INC = $(WDK_ROOT)\Include
W10_LIB = $(WDK_ROOT)\Lib

# Pick a WDK version that exists on your machine (10.0.22621.0 is a common one).
SDK_VER = 10.0.22621.0
KM_INC = $(W10_INC)\$(SDK_VER)\km
UM_INC = $(W10_INC)\$(SDK_VER)\um
KM_LIB = $(W10_LIB)\$(SDK_VER)\km\x64

C_DEFINES = -DKERNEL -DNDEBUG -D_WIN64 -D_AMD64_ -DDRIVER
C_FLAGS = -nologo -W4 -GS- -Gy -Gm- -GF -Zc:strictStrings -Zc:inline -EHs-c- -GR- -Oi -Os -DUNICODE -D_UNICODE
INCLUDES = -I. -I$(KM_INC) -I$(UM_INC) -I$(KM_INC)\crt

all: $(ROOTKIT).sys

$(ROOTKIT).obj: $(ROOTKIT).c public.h
	cl.exe $(C_FLAGS) $(C_DEFINES) $(INCLUDES) -Fo$(ROOTKIT).obj -c $(ROOTKIT).c

$(ROOTKIT).sys: $(ROOTKIT).obj
	link.exe -nologo -kernel -driver -subsystem:native -entry:DriverEntry -nodefaultlib -out:$(ROOTKIT).sys -machine:x64 \
		$(ROOTKIT).obj ntoskrnl.lib hal.lib $(KM_LIB)\BufferOverflowK.lib $(KM_LIB)\wdmsec.lib
	signtool sign /v /fd SHA256 /a $(ROOTKIT).sys

clean:
	-del *.obj *.sys *.pdb 2>NUL

.PHONY: all clean
