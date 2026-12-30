# CMake toolchain file for cross-compiling the RK3566 bookworm ARM64 targets
# from the WSL x86-64 host. Prepare the toolchain with:
#   sh tools/setup-arm64-toolchain.sh
set(CMAKE_SYSTEM_NAME Linux)
set(CMAKE_SYSTEM_PROCESSOR aarch64)

if(NOT DEFINED HMI_AARCH64_ROOT OR HMI_AARCH64_ROOT STREQUAL "")
    if(DEFINED ENV{HMI_AARCH64_ROOT} AND NOT "$ENV{HMI_AARCH64_ROOT}" STREQUAL "")
        set(_hmi_aarch64_default "$ENV{HMI_AARCH64_ROOT}")
    else()
        set(_hmi_aarch64_default "${CMAKE_CURRENT_LIST_DIR}/../../.cache/cross-aarch64")
    endif()
    set(HMI_AARCH64_ROOT "${_hmi_aarch64_default}" CACHE PATH "Debian 12 AArch64 toolchain and sysroot")
endif()
get_filename_component(HMI_AARCH64_ROOT "${HMI_AARCH64_ROOT}" ABSOLUTE)

if(NOT EXISTS "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-gcc" OR
   NOT EXISTS "${HMI_AARCH64_ROOT}/sysroot/usr/include/stdlib.h")
    message(FATAL_ERROR
        "AArch64 toolchain not found at ${HMI_AARCH64_ROOT}. "
        "Run: sh tools/setup-arm64-toolchain.sh")
endif()

set(CMAKE_SYSROOT "${HMI_AARCH64_ROOT}/sysroot")
set(CMAKE_C_COMPILER "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-gcc")
set(CMAKE_CXX_COMPILER "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-g++")
set(CMAKE_AR "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-ar" CACHE FILEPATH "" FORCE)
set(CMAKE_RANLIB "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-ranlib" CACHE FILEPATH "" FORCE)
set(CMAKE_STRIP "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-strip" CACHE FILEPATH "" FORCE)
set(CMAKE_LINKER "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-ld" CACHE FILEPATH "" FORCE)
set(CMAKE_NM "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-nm" CACHE FILEPATH "" FORCE)
set(CMAKE_OBJCOPY "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-objcopy" CACHE FILEPATH "" FORCE)
set(CMAKE_OBJDUMP "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-objdump" CACHE FILEPATH "" FORCE)
set(PKG_CONFIG_EXECUTABLE "${HMI_AARCH64_ROOT}/bin/hmi-aarch64-pkg-config" CACHE FILEPATH "" FORCE)
set(GLIB_CONFIG "${CMAKE_SYSROOT}/usr/lib/aarch64-linux-gnu/glib-2.0/include" CACHE FILEPATH "" FORCE)

set(CMAKE_FIND_ROOT_PATH "${CMAKE_SYSROOT}")
set(CMAKE_FIND_ROOT_PATH_MODE_PROGRAM NEVER)
set(CMAKE_FIND_ROOT_PATH_MODE_LIBRARY ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_INCLUDE ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_PACKAGE ONLY)
